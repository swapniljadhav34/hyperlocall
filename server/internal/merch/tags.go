package merch

// #tags: the admin creates them; stores attach existing tags to products they sell (up to
// merch.tags_per_product_max per product); customers search "#monsoon", autocomplete and see
// trending tags (counted per day from searches and adds, never per person).

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/promo"
)

// Tag is one #tag.
type Tag struct {
	Slug       string  `json:"slug"`
	LabelEN    string  `json:"label_en"`
	LabelHI    string  `json:"label_hi"`
	LabelMR    string  `json:"label_mr"`
	Kind       string  `json:"kind"`
	ServiceKey *string `json:"service_key"`
	IsActive   bool    `json:"is_active"`
	// Label is "#slug", ready to show.
	Label string `json:"label"`
}

// tagColumns are the columns read into Tag.
const tagColumns = `slug, label_en, label_hi, label_mr, kind, service_key, is_active`

// scanTag reads one Tag row.
func scanTag(row pgx.CollectableRow) (Tag, error) {
	var t Tag
	err := row.Scan(&t.Slug, &t.LabelEN, &t.LabelHI, &t.LabelMR, &t.Kind, &t.ServiceKey, &t.IsActive)
	t.Label = "#" + t.Slug
	return t, err
}

var (
	tagSlug  = regexp.MustCompile(`^[a-z0-9_]{2,30}$`)
	tagKinds = []string{"theme", "campaign", "brand", "diet", "occasion"}
)

// visibleTagSQL keeps active tags of no service or of a visible one ($n = visible keys).
func visibleTagSQL(visible string) string {
	return `t.is_active AND (t.service_key IS NULL OR t.service_key = ANY(` + visible + `))`
}

// tagSearch autocompletes active tags (?q=mon) the customer may see (?lat=&lng=).
func (s *Service) tagSearch(w http.ResponseWriter, r *http.Request) {
	here, err := s.Shop.Locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), "#")
	if len(q) > 30 {
		q = q[:30]
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+tagColumns+` FROM tags t WHERE `+visibleTagSQL("$1")+`
		AND (t.slug LIKE $2 || '%' OR lower(t.label_en) LIKE $2 || '%')
		ORDER BY (SELECT coalesce(sum(searches + adds), 0) FROM tag_stats_daily d WHERE d.tag_slug = t.slug AND d.day > current_date - 7) DESC, t.slug
		LIMIT 20`, here.Visible(), likeSafe(q))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanTag)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": orEmpty(list)})
}

// likeSafe makes typed text match itself inside LIKE.
func likeSafe(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// trendingTags lists the tags searched and added most in the last 7 days (?lat=&lng=).
func (s *Service) trendingTags(w http.ResponseWriter, r *http.Request) {
	here, err := s.Shop.Locate(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+tagColumns+` FROM tags t
		JOIN (SELECT tag_slug, sum(searches + 3 * adds) AS score FROM tag_stats_daily WHERE day > current_date - 7 GROUP BY tag_slug) d ON d.tag_slug = t.slug
		WHERE `+visibleTagSQL("$1")+` ORDER BY d.score DESC, t.slug LIMIT 20`, here.Visible())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanTag)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": orEmpty(list)})
}

// loadVisibleTag reads an active tag the viewer may see (404 otherwise, as if it did not exist).
func (s *Service) loadVisibleTag(ctx context.Context, slug string, v viewer) (Tag, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+tagColumns+` FROM tags t WHERE t.slug = $1 AND `+visibleTagSQL("$2"), slug, v.here.Visible())
	if err != nil {
		return Tag{}, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, scanTag)
	if db.IsNoRows(err) {
		return t, httpx.NotFound("This tag is not available here.")
	}
	return t, err
}

// tagPage is a tag's landing page: the tag and the first page of products.
func (s *Service) tagPage(w http.ResponseWriter, r *http.Request) {
	v, err := s.look(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := s.loadVisibleTag(r.Context(), r.PathValue("slug"), v)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := listing.Parse(r.URL.Query(), "popular", nil, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := s.Shop.Cards(r.Context(), v.here, catalog.Query{Tag: t.Slug}, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.TagSearched(r.Context(), t.Slug)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tag": t, "products": page.Products, "next_cursor": page.NextCursor, "sort": page.Sort})
}

// tagProducts pages through a tag's products (sorts and filters of package listing).
func (s *Service) tagProducts(w http.ResponseWriter, r *http.Request) {
	v, err := s.look(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	t, err := s.loadVisibleTag(r.Context(), r.PathValue("slug"), v)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := listing.Parse(r.URL.Query(), "popular", nil, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	page, err := s.Shop.Cards(r.Context(), v.here, catalog.Query{Tag: t.Slug}, p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// TagSearched counts one search of a tag for today (a count only; nothing about who searched).
func (s *Service) TagSearched(ctx context.Context, slug string) {
	_, _ = s.Pool.Exec(ctx, `INSERT INTO tag_stats_daily (tag_slug, day, searches) SELECT slug, current_date, 1 FROM tags WHERE slug = $1
		ON CONFLICT (tag_slug, day) DO UPDATE SET searches = tag_stats_daily.searches + 1`, slug)
}

// tagsAdded counts one add to basket for every tag of a product (for trending tags).
func (s *Service) tagsAdded(ctx context.Context, productID string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO tag_stats_daily (tag_slug, day, adds) SELECT pt.tag_slug, current_date, 1 FROM product_tags pt
		WHERE pt.product_id::text = $1 ON CONFLICT (tag_slug, day) DO UPDATE SET adds = tag_stats_daily.adds + 1`, productID)
	return err
}

// ---------------------------------------------------------------- console

// tagIn is a tag as the console sends it.
type tagIn struct {
	Slug       string  `json:"slug"`
	LabelEN    string  `json:"label_en"`
	LabelHI    string  `json:"label_hi"`
	LabelMR    string  `json:"label_mr"`
	Kind       string  `json:"kind"`
	ServiceKey *string `json:"service_key"`
	IsActive   *bool   `json:"is_active"`
}

// check validates a tag.
func (in *tagIn) check() error {
	var v httpx.Validator
	in.Slug = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.Slug)), "#")
	v.Check(tagSlug.MatchString(in.Slug), "slug", "2 to 30 lower-case letters, digits or _")
	in.LabelEN = v.Text("label_en", in.LabelEN, 1, 40)
	in.LabelHI = v.Text("label_hi", in.LabelHI, 0, 40)
	in.LabelMR = v.Text("label_mr", in.LabelMR, 0, 40)
	if in.Kind == "" {
		in.Kind = "theme"
	}
	v.Check(slices.Contains(tagKinds, in.Kind), "kind", "theme, campaign, brand, diet or occasion")
	if in.ServiceKey != nil && *in.ServiceKey == "" {
		in.ServiceKey = nil
	}
	return v.Err()
}

// adminTags lists tags (?q=) with how many products carry each.
func (s *Service) adminTags(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimPrefix(strings.ToLower(r.URL.Query().Get("q")), "#")
	rows, err := s.Pool.Query(r.Context(), `SELECT `+tagColumns+`, (SELECT count(*) FROM product_tags pt WHERE pt.tag_slug = t.slug)
		FROM tags t WHERE $1 = '' OR t.slug LIKE '%' || $1 || '%' OR lower(t.label_en) LIKE '%' || $1 || '%' ORDER BY t.slug LIMIT 500`, likeSafe(q))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var t Tag
		var n int
		err := row.Scan(&t.Slug, &t.LabelEN, &t.LabelHI, &t.LabelMR, &t.Kind, &t.ServiceKey, &t.IsActive, &n)
		t.Label = "#" + t.Slug
		return map[string]any{"tag": t, "products": n}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": orEmpty(list)})
}

// adminCreateTag adds a tag.
func (s *Service) adminCreateTag(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in tagIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO tags (slug, label_en, label_hi, label_mr, kind, service_key, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			in.Slug, in.LabelEN, in.LabelHI, in.LabelMR, in.Kind, in.ServiceKey, "admin:"+a.ID); err != nil {
			if db.IsUniqueViolation(err, "") {
				return httpx.Conflict("tag_exists", "This tag already exists.")
			}
			if db.IsCode(err, "23503") {
				return httpx.Unprocessable("bad_service", "Unknown service.")
			}
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "tag", EntityID: in.Slug, After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.Changed(r.Context())
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"tag": in})
}

// adminUpdateTag changes a tag's labels, kind, service or switches it off (the slug stays).
func (s *Service) adminUpdateTag(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in tagIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Slug = r.PathValue("slug")
	if err := in.check(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE tags SET label_en = $2, label_hi = $3, label_mr = $4, kind = $5, service_key = $6,
			is_active = coalesce($7, is_active) WHERE slug = $1`, in.Slug, in.LabelEN, in.LabelHI, in.LabelMR, in.Kind, in.ServiceKey, in.IsActive)
		if err != nil {
			if db.IsCode(err, "23503") {
				return httpx.Unprocessable("bad_service", "Unknown service.")
			}
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Tag not found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "tag", EntityID: in.Slug, After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.markProductsOfTag(r.Context(), in.Slug)
	s.Changed(r.Context())
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tag": in})
}

// markProductsOfTag re-prices the offers of a tag's products (tag-targeted promotions may change).
func (s *Service) markProductsOfTag(ctx context.Context, slug string) {
	_, _ = s.Pool.Exec(ctx, `INSERT INTO listing_dirty (offer_id) SELECT o.id FROM offers o JOIN product_tags pt ON pt.product_id = o.product_id
		WHERE pt.tag_slug = $1 ON CONFLICT (offer_id) DO NOTHING`, slug)
}

// tagsBody is {"tags":["monsoon","rainwear"]}.
type tagsBody struct {
	Tags []string `json:"tags"`
}

// cleanTags lower-cases, strips "#" and de-duplicates.
func cleanTags(in []string) ([]string, error) {
	out := []string{}
	var v httpx.Validator
	for _, t := range in {
		t = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(t)), "#")
		v.Check(tagSlug.MatchString(t), "tags", "unknown tag "+t)
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out, v.Err()
}

// setTags replaces the tags a given adder put on a product (by = "admin" replaces all). Tags must
// be active and fit the product's service; the total stays within merch.tags_per_product_max.
func (s *Service) setTags(ctx context.Context, tx pgx.Tx, productID string, tags []string, by string, all bool) error {
	var serviceKey string
	if err := tx.QueryRow(ctx, `SELECT c.service_key FROM products p JOIN categories c ON c.id = p.category_id WHERE p.id::text = $1`, productID).
		Scan(&serviceKey); err != nil {
		if db.IsNoRows(err) {
			return httpx.NotFound("Product not found.")
		}
		return err
	}
	var ok int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM tags WHERE slug = ANY($1) AND is_active AND (service_key IS NULL OR service_key = $2)`,
		tags, serviceKey).Scan(&ok); err != nil {
		return err
	}
	if ok != len(tags) {
		return httpx.Unprocessable("bad_tag", "Use active tags made for this product's service.")
	}
	del := `DELETE FROM product_tags WHERE product_id::text = $1 AND added_by = $2`
	if all {
		del = `DELETE FROM product_tags WHERE product_id::text = $1 AND $2 <> ''`
	}
	if _, err := tx.Exec(ctx, del, productID, by); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO product_tags (product_id, tag_slug, added_by) SELECT $1::uuid, unnest($2::text[]), $3
		ON CONFLICT (product_id, tag_slug) DO NOTHING`, productID, tags, by); err != nil {
		return err
	}
	var total int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_tags WHERE product_id::text = $1`, productID).Scan(&total); err != nil {
		return err
	}
	if limit := int(s.Settings.Int(promo.SettingTagsPerProductMax)); total > limit {
		return httpx.Unprocessable("too_many_tags", "A product can carry at most "+itoa(limit)+" tags.")
	}
	_, err := tx.Exec(ctx, `INSERT INTO listing_dirty (offer_id) SELECT id FROM offers WHERE product_id::text = $1 ON CONFLICT (offer_id) DO NOTHING`, productID)
	return err
}

// adminSetTags replaces all of a product's tags. Body: {"tags":[...]}.
func (s *Service) adminSetTags(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in tagsBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tags, err := cleanTags(in.Tags)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.setTags(r.Context(), tx, id, tags, "admin:"+a.ID, true); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "set_tags", Entity: "product", EntityID: id,
			After: tags})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
}

// partnerTags lets a store find tags to attach (?q=): active tags of its services or of none.
func (s *Service) partnerTags(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	keys, err := s.Catalog.StoreServices(r.Context(), p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), "#")
	rows, err := s.Pool.Query(r.Context(), `SELECT `+tagColumns+` FROM tags t WHERE `+visibleTagSQL("$1")+`
		AND ($2 = '' OR t.slug LIKE $2 || '%' OR lower(t.label_en) LIKE $2 || '%') ORDER BY t.slug LIMIT 50`, keys, likeSafe(q))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanTag)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": orEmpty(list), "max_per_product": s.Settings.Int(promo.SettingTagsPerProductMax)})
}

// partnerSetTags sets the tags this store put on a product it sells (tags others added stay).
// Body: {"tags":[...]}.
func (s *Service) partnerSetTags(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in tagsBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	tags, err := cleanTags(in.Tags)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.EditProducts); err != nil {
			return err
		}
		var sells bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM offers WHERE store_id::text = $1 AND product_id::text = $2)`, p.StoreID, id).
			Scan(&sells); err != nil {
			return err
		}
		if !sells {
			return httpx.Forbidden("Tag only products your store sells.")
		}
		if err := s.setTags(r.Context(), tx, id, tags, "store:"+p.StoreID, false); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "set_tags", Entity: "product", EntityID: id,
			After: tags})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tags": tags})
}
