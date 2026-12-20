package studio

// GET /v1/screens/{slug} and GET /v1/stores/{store_id}/screens/{slug}: the live screen for the
// caller. The compiled doc for their zone is read from Valkey; blocks above their app version, and
// anything tied to a vertical the Switchboard hides from them, are removed; copy is put in their
// language; the first blocks' items are hydrated in the same answer. The answer carries a strong
// ETag of its exact bytes, and If-None-Match with that tag gets 304 Not Modified.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"hyperlocall/internal/httpx"
)

// screen answers GET /v1/screens/{slug...}.
func (s *Service) screen(w http.ResponseWriter, r *http.Request) {
	s.serveScreen(w, r, ScopeGlobal, r.PathValue("slug"))
}

// storeScreen answers GET /v1/stores/{store_id}/screens/{slug...}.
func (s *Service) storeScreen(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("store_id")
	var canSell bool
	if uuidRe.MatchString(id) {
		_ = s.Pool.QueryRow(r.Context(), `SELECT can_sell FROM stores WHERE id = $1::uuid`, id).Scan(&canSell)
	}
	if !canSell {
		httpx.WriteError(w, r, httpx.NotFound("This store is not available."))
		return
	}
	s.serveScreen(w, r, id, r.PathValue("slug"))
}

func (s *Service) serveScreen(w http.ResponseWriter, r *http.Request, scope, slug string) {
	if !slugRe.MatchString(slug) || strings.HasPrefix(slug, "slot:") {
		httpx.WriteError(w, r, httpx.NotFound("Page not found."))
		return
	}
	v, err := s.viewerOf(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var c *Compiled
	if token := r.Header.Get("X-Studio-Preview"); token != "" {
		v.preview = true
		c, err = s.previewCompiled(r.Context(), token, scope, slug)
	} else {
		c, err = s.compiledForViewer(r.Context(), scope, slug, v)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if c == nil {
		httpx.WriteError(w, r, httpx.NotFound("This page is not available here."))
		return
	}
	if c.DocKind == KindVerticalHome {
		base, _ := splitCitySlug(c.Slug)
		if key := strings.TrimPrefix(base, verticalSlugPrefix); !v.Visible(key) {
			httpx.WriteError(w, r, httpx.NotFound("This service is not available here."))
			return
		}
	}
	scr, err := s.render(r.Context(), v, c, aboveFoldBlocks, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeTagged(w, r, scr)
}

// render turns a compiled doc into the caller's screen, hydrating the first n blocks.
func (s *Service) render(ctx context.Context, v *viewer, c *Compiled, n int, sc *slotContext) (Screen, error) {
	scr := Screen{Doc: ScreenDoc{Slug: c.Slug, DocKind: c.DocKind, TenantScope: c.TenantScope, Version: c.Version, Etag: c.Etag},
		Theme: c.Theme, Blocks: []Block{}, Hydrated: map[string]Hydration{}}
	for _, t := range c.Tabs {
		if t.ServiceKey != homeTabKey && !v.Visible(t.ServiceKey) {
			continue // off, or testing and the caller is not a tester
		}
		if !v.actionShown(t.Action) {
			continue
		}
		scr.Tabs = append(scr.Tabs, ScreenTab{ServiceKey: t.ServiceKey, Label: t.Label.In(v.lang), Icon: t.Icon, PaletteID: t.PaletteID,
			Testing: v.testing[t.ServiceKey], Action: t.Action})
	}
	now := time.Now()
	var blocks []Block
	if err := json.Unmarshal(rawJSON(c.Blocks), &blocks); err != nil { // a private copy to prune and localise
		return scr, err
	}
	for _, b := range blocks {
		if !versionAtLeast(v.appVer, b.MinAppVersion) {
			continue
		}
		if b.ServiceKey != "" && !v.Visible(b.ServiceKey) {
			continue
		}
		if b.Action != nil && !v.actionShown(*b.Action) {
			continue
		}
		if b.DataRef != nil && b.DataRef.Vertical != "" && !v.Visible(b.DataRef.Vertical) {
			continue
		}
		if !s.showNow(ctx, v, b.Props, now) {
			continue
		}
		props, keep := pruneProps(v, b.Props)
		if !keep {
			continue
		}
		b.Props = localize(props, v.lang).(map[string]any)
		scr.Blocks = append(scr.Blocks, b)
	}
	drop := map[string]bool{}
	for i, b := range scr.Blocks {
		// Legos' own lists (in a custom section, or inside a banner or popup) always come with the
		// page: the app cannot fetch them later. The block's own list comes for the first n blocks.
		parts := legoRefs(b.Props)
		own := b.DataRef != nil && i < n
		if !own && len(parts) == 0 {
			continue
		}
		var h Hydration
		if own {
			var err error
			if h, err = s.hydrate(ctx, v, c.TenantScope, *b.DataRef, sc); err != nil {
				return scr, err
			}
		}
		for path, ref := range parts {
			ph, err := s.hydrate(ctx, v, c.TenantScope, ref, sc)
			if err != nil {
				return scr, err
			}
			if h.Parts == nil {
				h.Parts = map[string]Hydration{}
			}
			h.Parts[path] = ph
		}
		scr.Hydrated[b.ID] = h
		if !v.preview && hideWhenEmpty(b.Props) && h.empty() {
			drop[b.ID] = true
		}
	}
	if len(drop) > 0 {
		kept := scr.Blocks[:0]
		for _, b := range scr.Blocks {
			if !drop[b.ID] {
				kept = append(kept, b)
			}
		}
		scr.Blocks = kept
	}
	return scr, nil
}

// pruneProps removes list entries whose action leads into a vertical the caller cannot see. A
// block whose list ends up empty is dropped (keep false).
func pruneProps(v *viewer, props map[string]any) (map[string]any, bool) {
	for k, val := range props {
		list, ok := val.([]any)
		if !ok {
			continue
		}
		kept := list[:0]
		for _, it := range list {
			if m, ok := it.(map[string]any); ok {
				if a, err := asAction(m["action"]); err == nil && m["action"] != nil && !v.actionShown(a) {
					continue
				}
				if key, _ := m["service_key"].(string); key != "" && !v.Visible(key) {
					continue
				}
			}
			kept = append(kept, it)
		}
		if len(list) > 0 && len(kept) == 0 {
			return props, false
		}
		props[k] = kept
	}
	return props, true
}

// localize replaces every {en, hi, mr} text with the caller's language.
func localize(v any, lang string) any {
	switch x := v.(type) {
	case []any:
		for i := range x {
			x[i] = localize(x[i], lang)
		}
		return x
	case map[string]any:
		if t, ok := asLocalized(x); ok {
			return t.In(lang)
		}
		for k := range x {
			x[k] = localize(x[k], lang)
		}
		return x
	}
	return v
}

// asLocalized reads {en, hi?, mr?} (only those keys, en present).
func asLocalized(m map[string]any) (LocalizedText, bool) {
	var t LocalizedText
	if _, ok := m["en"].(string); !ok || len(m) > 3 {
		return t, false
	}
	for k, val := range m {
		s, ok := val.(string)
		if !ok {
			return t, false
		}
		switch k {
		case "en":
			t.EN = s
		case "hi":
			t.HI = s
		case "mr":
			t.MR = s
		default:
			return t, false
		}
	}
	return t, true
}

// writeTagged writes v as JSON with a strong ETag of its bytes, or 304 when the caller has it.
func writeTagged(w http.ResponseWriter, r *http.Request, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:16]) + `"`
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Vary", "Accept-Language, X-Zone-Id, X-App-Version, Authorization")
	if etagMatches(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// etagMatches reports whether If-None-Match names tag (weak tags compare equal, per RFC 9110).
func etagMatches(header, tag string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimPrefix(strings.TrimSpace(part), "W/")
		if part == tag || part == "*" {
			return true
		}
	}
	return false
}
