package extras

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/services"
)

// Suggestion is one row under the search box.
type Suggestion struct {
	Kind  string `json:"kind"` // category, brand, product or term
	ID    string `json:"id,omitempty"`
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`
	Link  string `json:"link"`

	sim float64
}

// kindRank orders the groups: categories and brands, then products, then popular terms.
var kindRank = map[string]int{"category": 0, "brand": 0, "product": 1, "term": 2}

// rankSuggestions sorts by group, then prefix matches before typo matches, then closeness; at most 10.
func rankSuggestions(q string, in []Suggestion) []Suggestion {
	q = strings.ToLower(q)
	prefix := func(s Suggestion) bool {
		l := strings.ToLower(s.Label)
		if strings.HasPrefix(l, q) {
			return true
		}
		for _, w := range strings.Fields(l) {
			if strings.HasPrefix(w, q) {
				return true
			}
		}
		return false
	}
	sort.SliceStable(in, func(i, j int) bool {
		a, b := in[i], in[j]
		if kindRank[a.Kind] != kindRank[b.Kind] {
			return kindRank[a.Kind] < kindRank[b.Kind]
		}
		if pa, pb := prefix(a), prefix(b); pa != pb {
			return pa
		}
		return a.sim > b.sim
	})
	seen := map[string]bool{}
	out := make([]Suggestion, 0, 10)
	for _, s := range in {
		k := s.Kind + "|" + strings.ToLower(s.Label)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
		if len(out) == 10 {
			break
		}
	}
	return out
}

// pointOf reads ?lat=&lng=.
func pointOf(r *http.Request) (float64, float64, bool) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lng, err2 := strconv.ParseFloat(r.URL.Query().Get("lng"), 64)
	return lat, lng, err1 == nil && err2 == nil && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

// visibleAt is the place and the services a person may see at a point.
func (s *Service) visibleAt(ctx context.Context, r *http.Request, lat, lng float64) (services.Place, []string, error) {
	place, err := services.Locate(ctx, s.Pool, lat, lng)
	if err != nil {
		return place, nil, err
	}
	phone := ""
	if id := s.callerID(r); id != "" {
		_ = s.Pool.QueryRow(ctx, `SELECT coalesce(phone, '') FROM users WHERE id::text = $1`, id).Scan(&phone)
	}
	keys, err := s.Catalog.VisibleKeys(ctx, place, phone)
	return place, keys, err
}

func (s *Service) callerID(r *http.Request) string {
	if s.CallerID == nil {
		return ""
	}
	return s.CallerID(r)
}

// suggest answers GET /v1/search/suggest?q&lat&lng: categories and brands, in-stock products near
// the point, then popular terms of the zone; prefix matches first, then typo matches (pg_trgm).
func (s *Service) suggest(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.Join(strings.Fields(r.URL.Query().Get("q")), " "))
	if n := len([]rune(q)); n < 1 || n > 60 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_query", "Type 1 to 60 characters."))
		return
	}
	lat, lng, ok := pointOf(r)
	if !ok {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_point", "Send lat and lng."))
		return
	}
	ctx := r.Context()
	place, keys, err := s.visibleAt(ctx, r, lat, lng)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cacheKey := "extras:suggest:" + strconv.FormatInt(place.ZoneID, 10) + ":" + strings.Join(keys, ",") + ":" + q
	if s.Cache != nil {
		if b, err := s.Cache.Get(ctx, cacheKey); err == nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write(b)
			return
		}
	}
	items, err := s.findSuggestions(ctx, q, lat, lng, place.ZoneID, keys)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	body, _ := json.Marshal(map[string]any{"items": items})
	if s.Cache != nil {
		_ = s.Cache.Set(ctx, cacheKey, body, 5*time.Minute)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

// findSuggestions runs the three lookups and ranks them.
func (s *Service) findSuggestions(ctx context.Context, q string, lat, lng float64, zoneID int64, keys []string) ([]Suggestion, error) {
	if len(keys) == 0 {
		return []Suggestion{}, nil
	}
	like := escapeLike(q) + "%"
	scan := func(rows pgx.Rows, err error) ([]Suggestion, error) {
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Suggestion, error) {
			var x Suggestion
			return x, row.Scan(&x.Kind, &x.ID, &x.Label, &x.Sub, &x.sim)
		})
	}
	var all []Suggestion
	cats, err := scan(s.Pool.Query(ctx, `SELECT 'category', c.id::text, c.name_en, '', similarity(lower(c.name_en), $1)
		FROM categories c WHERE c.is_active AND c.service_key = ANY($2) AND (lower(c.name_en) LIKE $3 OR lower(c.name_en) LIKE '% ' || $3 OR similarity(lower(c.name_en), $1) > 0.3)
		ORDER BY 5 DESC LIMIT 5`, q, keys, like))
	if err != nil {
		return nil, err
	}
	all = append(all, cats...)
	brands, err := scan(s.Pool.Query(ctx, `SELECT 'brand', b.id::text, b.name, '', similarity(lower(b.name), $1)
		FROM brands b WHERE (lower(b.name) LIKE $2 OR similarity(lower(b.name), $1) > 0.3)
		  AND EXISTS (SELECT 1 FROM products p JOIN categories c ON c.id = p.category_id WHERE p.brand_id = b.id AND p.status = 'approved' AND c.service_key = ANY($3))
		ORDER BY 5 DESC LIMIT 3`, q, like, keys))
	if err != nil {
		return nil, err
	}
	all = append(all, brands...)
	products, err := scan(s.Pool.Query(ctx, `SELECT DISTINCT ON (p.id) 'product', p.id::text, p.name, p.unit_label, similarity(lower(p.name), $1)
		FROM products p JOIN categories c ON c.id = p.category_id JOIN offers o ON o.product_id = p.id AND o.is_active
		JOIN stores st ON st.id = o.store_id AND st.can_sell JOIN stock sk ON sk.offer_id = o.id AND sk.on_hand - sk.held > 0
		WHERE p.status = 'approved' AND c.service_key = ANY($2) AND (lower(p.name) LIKE $3 OR lower(p.name) LIKE '% ' || $3 OR similarity(lower(p.name), $1) > 0.3)
		  AND ST_DWithin(st.location, ST_SetSRID(ST_MakePoint($5, $4), 4326)::geography, st.delivery_radius_m)
		LIMIT 8`, q, keys, like, lat, lng))
	if err != nil {
		return nil, err
	}
	all = append(all, products...)
	if zoneID > 0 {
		terms, err := scan(s.Pool.Query(ctx, `SELECT 'term', '', term, '', similarity(term, $1) FROM search_terms_daily
			WHERE zone_id = $2 AND day >= current_date - 14 AND (term LIKE $3 OR similarity(term, $1) > 0.3)
			GROUP BY term HAVING sum(devices) >= 5 AND sum(searches) > sum(results_zero) ORDER BY sum(searches) DESC LIMIT 4`, q, zoneID, like))
		if err != nil {
			return nil, err
		}
		all = append(all, terms...)
	}
	for i := range all {
		all[i].Link = linkOf(all[i])
	}
	return rankSuggestions(q, all), nil
}

// linkOf is the app route a suggestion opens.
func linkOf(x Suggestion) string {
	switch x.Kind {
	case "category":
		return "/categories/" + x.ID
	case "brand":
		return "/brands/" + x.ID
	case "product":
		return "/products/" + x.ID
	}
	return "/search?q=" + strings.ReplaceAll(x.Label, " ", "+")
}

// escapeLike escapes LIKE wildcards in typed text.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

var barcode = regexp.MustCompile(`^[0-9]{8}$|^[0-9]{12,14}$`)

// byCode answers GET /v1/barcodes/{code}: a barcode's product, or 404.
func (s *Service) byCode(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if !barcode.MatchString(code) {
		httpx.WriteError(w, r, httpx.NotFound("No product with this code."))
		return
	}
	var id string
	err := s.Pool.QueryRow(r.Context(), `SELECT id::text FROM products WHERE gtin = $1 AND status = 'approved'`, code).Scan(&id)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("No product with this code."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"product_id": id})
}
