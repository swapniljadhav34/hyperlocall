package experience

// The console's content screens: tab icons, titles, colours and order; banners per tab; store
// heroes (stores propose, the admin approves); texts in English, Hindi and Marathi. Every change is
// audited. Pictures must be public files that are ready; links are app routes, never outside sites.

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/perms"
)

// cmsRoutes registers the content endpoints.
func (s *Service) cmsRoutes(mux *http.ServeMux) {
	look := perms.AdminRoute(s.Tokens, perms.AdminLookEdit)
	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("PUT /v1/admin/tabs/{key}", look(http.HandlerFunc(s.saveTab)))
	mux.Handle("GET /v1/admin/banners", read(http.HandlerFunc(s.listBanners)))
	mux.Handle("POST /v1/admin/banners", look(http.HandlerFunc(s.saveBanner)))
	mux.Handle("PUT /v1/admin/banners/{id}", look(http.HandlerFunc(s.saveBanner)))
	mux.Handle("GET /v1/admin/heroes", read(http.HandlerFunc(s.listHeroes)))
	mux.Handle("POST /v1/admin/heroes/{id}/{decision}", look(http.HandlerFunc(s.decideHero)))
	mux.Handle("GET /v1/admin/texts", read(http.HandlerFunc(s.listTexts)))
	mux.Handle("PUT /v1/admin/texts/{key}", look(http.HandlerFunc(s.saveText)))
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("POST /v1/partner/store/hero", partner(http.HandlerFunc(s.proposeHero)))
}

// publicReady checks that a media id is a ready public file (with a fallback if it is not a picture).
func publicReady(ctx context.Context, q db.Querier, id string) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM media_assets WHERE id::text = $1 AND visibility = 'public' AND status = 'ready')`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return httpx.Unprocessable("bad_media", "Upload the picture first (a public, working file).")
	}
	return nil
}

// colour is #RRGGBB.
var colour = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// saveTab changes a service tab's icon, titles, colour and order. Body: icon_media_id, title_en,
// title_hi, title_mr, accent_color, sort_order.
func (s *Service) saveTab(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		IconMediaID *string `json:"icon_media_id"`
		TitleEN     string  `json:"title_en"`
		TitleHI     string  `json:"title_hi"`
		TitleMR     string  `json:"title_mr"`
		AccentColor string  `json:"accent_color"`
		SortOrder   int     `json:"sort_order"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	en := v.Text("title_en", req.TitleEN, 0, 40)
	hi := v.Text("title_hi", req.TitleHI, 0, 40)
	mr := v.Text("title_mr", req.TitleMR, 0, 40)
	v.Check(colour.MatchString(req.AccentColor), "accent_color", "a colour like #F4741C")
	v.Check(req.SortOrder >= 0 && req.SortOrder <= 1000, "sort_order", "0 to 1000")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if req.IconMediaID != nil {
			if err := publicReady(r.Context(), tx, *req.IconMediaID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(r.Context(), `UPDATE services SET icon_media_id = $2, tab_title_en = $3, tab_title_hi = $4, tab_title_mr = $5, accent_color = $6,
			sort_order = $7, updated_by = $8, updated_at = now() WHERE key = $1`, r.PathValue("key"), req.IconMediaID, en, hi, mr, req.AccentColor, req.SortOrder, "admin:"+a.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Service not found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "save_tab", Entity: "service", EntityID: r.PathValue("key")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.Catalog.Invalidate()
	s.Changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// BannerIn is a banner as the console sends it.
type BannerIn struct {
	ServiceKey string     `json:"service_key"` // "" = home
	TitleEN    string     `json:"title_en"`
	TitleHI    string     `json:"title_hi"`
	TitleMR    string     `json:"title_mr"`
	MediaID    string     `json:"media_id"`
	Link       string     `json:"link"`
	Audience   string     `json:"audience"`
	CityIDs    []int64    `json:"city_ids"`
	StartsAt   *time.Time `json:"starts_at"`
	EndsAt     *time.Time `json:"ends_at"`
	SortOrder  int        `json:"sort_order"`
	IsActive   bool       `json:"is_active"`
}

// appRoute is a link inside the app (never an outside address).
var appRoute = regexp.MustCompile(`^(/[a-z0-9/_-]{0,120})?$`)

// saveBanner adds (POST) or changes (PUT) a banner.
func (s *Service) saveBanner(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in BannerIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	en := v.Text("title_en", in.TitleEN, 1, 80)
	hi := v.Text("title_hi", in.TitleHI, 0, 80)
	mr := v.Text("title_mr", in.TitleMR, 0, 80)
	v.Check(appRoute.MatchString(in.Link), "link", "an app route like /tabs/essentials (no outside links)")
	if in.Audience == "" {
		in.Audience = "all"
	}
	v.Check(slices.Contains([]string{"all", "new", "returning"}, in.Audience), "audience", "all, new or returning")
	v.Check(in.StartsAt == nil || in.EndsAt == nil || in.EndsAt.After(*in.StartsAt), "ends_at", "after the start")
	v.Check(len(in.CityIDs) <= 50, "city_ids", "up to 50 cities")
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.CityIDs == nil {
		in.CityIDs = []int64{}
	}
	var service *string
	if in.ServiceKey != "" {
		service = &in.ServiceKey
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := publicReady(r.Context(), tx, in.MediaID); err != nil {
			return err
		}
		var err error
		if id == "" {
			err = tx.QueryRow(r.Context(), `INSERT INTO banners (service_key, title_en, title_hi, title_mr, media_id, link, audience, city_ids, starts_at, ends_at,
				sort_order, is_active, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id::text`,
				service, en, hi, mr, in.MediaID, in.Link, in.Audience, in.CityIDs, in.StartsAt, in.EndsAt, in.SortOrder, in.IsActive, "admin:"+a.ID).Scan(&id)
		} else {
			var tag interface{ RowsAffected() int64 }
			tag, err = tx.Exec(r.Context(), `UPDATE banners SET service_key = $2, title_en = $3, title_hi = $4, title_mr = $5, media_id = $6, link = $7, audience = $8,
				city_ids = $9, starts_at = $10, ends_at = $11, sort_order = $12, is_active = $13 WHERE id::text = $1`,
				id, service, en, hi, mr, in.MediaID, in.Link, in.Audience, in.CityIDs, in.StartsAt, in.EndsAt, in.SortOrder, in.IsActive)
			if err == nil && tag.RowsAffected() == 0 {
				err = httpx.NotFound("Banner not found.")
			}
		}
		if db.IsCheckViolation(err) || isForeignKey(err) {
			return httpx.Unprocessable("bad_banner", "Check the tab and the dates.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "save_banner", Entity: "banner", EntityID: id})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.Changed(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id})
}

// isForeignKey reports whether err is a foreign-key refusal (an unknown service).
func isForeignKey(err error) bool { return err != nil && db.IsCode(err, "23503") }

// listBanners lists every banner for the console.
func (s *Service) listBanners(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, coalesce(service_key, ''), title_en, media_id::text, link, audience, starts_at, ends_at, sort_order, is_active
		FROM banners ORDER BY service_key NULLS FIRST, sort_order LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, svc, title, mediaID, link, audience string
		var starts, ends *time.Time
		var order int
		var active bool
		err := row.Scan(&id, &svc, &title, &mediaID, &link, &audience, &starts, &ends, &order, &active)
		return map[string]any{"id": id, "service_key": svc, "title_en": title, "media_id": mediaID, "link": link, "audience": audience,
			"starts_at": starts, "ends_at": ends, "sort_order": order, "is_active": active}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"banners": list})
}

// proposeHero is a store proposing its hero picture (owner or manager with the "change the store
// page" power). The admin approves it before customers see it. Body: {"media_id":"...","headline":"..."}.
func (s *Service) proposeHero(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		MediaID  string `json:"media_id"`
		Headline string `json:"headline"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	headline := v.Text("headline", req.Headline, 0, 80)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if err := perms.Require(r.Context(), tx, p, perms.DesignStore); err != nil {
			return err
		}
		if err := media.Owned(r.Context(), tx, []string{req.MediaID}, p); err != nil {
			return err
		}
		if err := publicReady(r.Context(), tx, req.MediaID); err != nil {
			return err
		}
		// A new proposal replaces one still waiting.
		if _, err := tx.Exec(r.Context(), `UPDATE store_heroes SET status = 'replaced' WHERE store_id::text = $1 AND status = 'proposed'`, p.StoreID); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO store_heroes (store_id, media_id, headline) VALUES ($1, $2, $3) RETURNING id::text`,
			p.StoreID, req.MediaID, headline).Scan(&id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "propose_hero", Entity: "store_hero", EntityID: id})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "proposed"})
}

// listHeroes lists store heroes (?status=proposed by default).
func (s *Service) listHeroes(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if !slices.Contains([]string{"approved", "rejected", "replaced"}, status) {
		status = "proposed"
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT h.id::text, h.store_id::text, st.name, h.media_id::text, h.headline, h.created_at FROM store_heroes h
		JOIN stores st ON st.id = h.store_id WHERE h.status = $1 ORDER BY h.created_at LIMIT 200`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, store, name, mediaID, headline string
		var at time.Time
		err := row.Scan(&id, &store, &name, &mediaID, &headline, &at)
		return map[string]any{"id": id, "store_id": store, "store_name": name, "media_id": mediaID, "headline": headline, "created_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"heroes": list})
}

// decideHero approves (replacing the store's current hero) or rejects (with a note) a proposal.
func (s *Service) decideHero(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	decision := r.PathValue("decision")
	if decision != "approve" && decision != "reject" {
		httpx.WriteError(w, r, httpx.NotFound("No such decision."))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if decision == "reject" && len([]rune(req.Note)) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("note_needed", "Say why, so the store can fix it."))
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var store string
		err := tx.QueryRow(r.Context(), `SELECT store_id::text FROM store_heroes WHERE id::text = $1 AND status = 'proposed' FOR UPDATE`, r.PathValue("id")).Scan(&store)
		if db.IsNoRows(err) {
			return httpx.NotFound("No proposal waiting.")
		}
		if err != nil {
			return err
		}
		next := "rejected"
		if decision == "approve" {
			next = "approved"
			if _, err := tx.Exec(r.Context(), `UPDATE store_heroes SET status = 'replaced' WHERE store_id::text = $1 AND status = 'approved'`, store); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE store_heroes SET status = $2, note = $3, decided_by = $4, decided_at = now() WHERE id::text = $1`,
			r.PathValue("id"), next, req.Note, "admin:"+a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: decision + "_hero", Entity: "store_hero",
			EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.Changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// listTexts lists every editable text.
func (s *Service) listTexts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT key, en, hi, mr, updated_at FROM texts ORDER BY key`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var key, en, hi, mr string
		var at time.Time
		err := row.Scan(&key, &en, &hi, &mr, &at)
		return map[string]any{"key": key, "en": en, "hi": hi, "mr": mr, "updated_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"texts": list})
}

// textKey is an editable text's key.
var textKey = regexp.MustCompile(`^[a-z0-9_.]{2,80}$`)

// saveText adds or changes a text in the three languages. Body: {"en":"...","hi":"...","mr":"..."}.
func (s *Service) saveText(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		EN string `json:"en"`
		HI string `json:"hi"`
		MR string `json:"mr"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(textKey.MatchString(r.PathValue("key")), "key", "letters, digits, dots and underscores")
	en := v.Text("en", req.EN, 1, 500)
	hi := v.Text("hi", req.HI, 0, 500)
	mr := v.Text("mr", req.MR, 0, 500)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO texts (key, en, hi, mr, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (key) DO UPDATE SET en = EXCLUDED.en, hi = EXCLUDED.hi, mr = EXCLUDED.mr, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			r.PathValue("key"), en, hi, mr, "admin:"+a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "save_text", Entity: "text", EntityID: r.PathValue("key")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.Changed(r.Context())
	w.WriteHeader(http.StatusNoContent)
}
