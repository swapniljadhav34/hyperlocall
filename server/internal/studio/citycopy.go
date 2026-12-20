package studio

// City copies: a page can have its own copy for one city. The copy is a normal Studio page whose
// slug is the page's slug plus ":city<id>" (home:city3), edited, saved and published like any other
// page. A customer whose place is in that city gets the city's live copy; everyone else (and that
// city, until its copy is live) gets the main page. Apps ask for "home" as always, so a new copy
// needs no app update. Slots are the same in every city.

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"hyperlocall/internal/httpx"
)

var citySuffixRe = regexp.MustCompile(`^(.+):city([1-9][0-9]{0,9})$`)

// splitCitySlug reads "home:city3" as ("home", 3); a slug without the suffix is (slug, 0).
func splitCitySlug(slug string) (string, int64) {
	m := citySuffixRe.FindStringSubmatch(slug)
	if m == nil {
		return slug, 0
	}
	id, _ := strconv.ParseInt(m[2], 10, 64)
	return m[1], id
}

// citySlug is the slug of [slug]'s copy for city [id].
func citySlug(slug string, id int64) string { return slug + ":city" + strconv.FormatInt(id, 10) }

// cityCopies remembers which city copies are live, for half a minute, so a city without a copy
// costs no extra lookup.
type cityCopies struct {
	mu   sync.Mutex
	at   time.Time
	live map[string]bool // scope + "\x00" + slug
}

func (c *cityCopies) forget() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

// hasLiveCityCopy says whether [slug] (a city copy's slug) has a live version under [scope].
func (s *Service) hasLiveCityCopy(ctx context.Context, scope, slug string) bool {
	c := &s.copies
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) > 30*time.Second {
		rows, err := s.Pool.Query(ctx, `SELECT tenant_scope, slug FROM studio_docs
			WHERE slug ~ ':city[0-9]+$' AND live_version IS NOT NULL AND status <> 'ARCHIVED'
			AND (expire_at IS NULL OR expire_at > now())`)
		if err != nil {
			slog.WarnContext(ctx, "studio: city copies", "err", err)
			return c.live[scope+"\x00"+slug]
		}
		live := map[string]bool{}
		for rows.Next() {
			var sc, sl string
			if rows.Scan(&sc, &sl) == nil {
				live[sc+"\x00"+sl] = true
			}
		}
		rows.Close()
		c.live, c.at = live, time.Now()
	}
	return c.live[scope+"\x00"+slug]
}

// compiledForViewer is the page a viewer gets: their city's live copy, else the main page.
func (s *Service) compiledForViewer(ctx context.Context, scope, slug string, v *viewer) (*Compiled, error) {
	if v.cityID > 0 {
		if cs := citySlug(slug, v.cityID); s.hasLiveCityCopy(ctx, scope, cs) {
			c, err := s.compiled(ctx, scope, cs, v.zoneID)
			if err != nil || c != nil {
				return c, err
			}
		}
	}
	return s.compiled(ctx, scope, slug, v.zoneID)
}

// StudioCity is a city the Studio can make copies for: its centre (the middle of its active
// areas) and the copy of the asked page, if there is one.
type StudioCity struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	Shops      int     `json:"shops"`
	CopyID     string  `json:"copy_id,omitempty"`
	CopyStatus string  `json:"copy_status,omitempty"`
}

// studioCities answers GET /v1/admin/studio/cities?slug=home&scope=GLOBAL: the cities with areas,
// each with its count of selling shops and its copy of that page.
func (s *Service) studioCities(w http.ResponseWriter, r *http.Request) {
	slug, scope := r.URL.Query().Get("slug"), r.URL.Query().Get("scope")
	if scope == "" {
		scope = ScopeGlobal
	}
	base, _ := splitCitySlug(slug)
	rows, err := s.Pool.Query(r.Context(), `SELECT c.id, c.name,
			ST_Y(ST_Centroid(ST_Collect(z.area::geometry))), ST_X(ST_Centroid(ST_Collect(z.area::geometry))),
			(SELECT count(*) FROM stores st WHERE st.city_id = c.id AND st.can_sell),
			coalesce(d.id::text, ''), coalesce(d.status, '')
		FROM cities c JOIN zones z ON z.city_id = c.id AND z.is_active
		LEFT JOIN studio_docs d ON d.tenant_scope = $1 AND d.slug = $2 || ':city' || c.id AND d.status <> 'ARCHIVED'
		WHERE c.is_active
		GROUP BY c.id, c.name, d.id, d.status ORDER BY c.name`, scope, base)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	out := []StudioCity{}
	for rows.Next() {
		var c StudioCity
		if err := rows.Scan(&c.ID, &c.Name, &c.Lat, &c.Lng, &c.Shops, &c.CopyID, &c.CopyStatus); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"base_slug": base, "cities": out})
}
