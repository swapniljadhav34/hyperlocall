package ads

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
)

// Service sells and serves ads.
type Service struct {
	Pool     *pgxpool.Pool
	Tokens   *auth.Tokens
	Settings *settings.Store
	Catalog  *services.Catalog
	// Shop lists the sponsored add-on at the basket.
	Shop *catalog.Service
	// Key signs ad tokens (derived from the server secret).
	Key []byte
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Now returns the current time (tests may fix it).
	Now func() time.Time
}

// now returns the current time.
func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Routes registers the endpoints. Brands have no login: the console creates their campaigns.
func (s *Service) Routes(mux *http.ServeMux) {

	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/ads/campaigns", partner(http.HandlerFunc(s.partnerCampaigns)))
	mux.Handle("POST /v1/partner/ads/campaigns", partner(http.HandlerFunc(s.partnerCreateCampaign)))
	mux.Handle("PATCH /v1/partner/ads/campaigns/{id}", partner(http.HandlerFunc(s.partnerStopCampaign)))
	mux.Handle("POST /v1/partner/ads/campaigns/{id}/creatives", partner(http.HandlerFunc(s.partnerAddCreative)))

	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	edit := perms.AdminRoute(s.Tokens, perms.AdminPromoEdit)
	mux.Handle("GET /v1/admin/ads/campaigns", read(http.HandlerFunc(s.adminCampaigns)))
	mux.Handle("POST /v1/admin/ads/campaigns", edit(http.HandlerFunc(s.adminCreateCampaign)))
	mux.Handle("PATCH /v1/admin/ads/campaigns/{id}", edit(http.HandlerFunc(s.adminUpdateCampaign)))
	mux.Handle("POST /v1/admin/ads/campaigns/{id}/{decision}", edit(http.HandlerFunc(s.adminDecideCampaign)))
	mux.Handle("POST /v1/admin/ads/campaigns/{id}/creatives", edit(http.HandlerFunc(s.adminAddCreative)))
	mux.Handle("POST /v1/admin/ads/creatives/{id}/{decision}", edit(http.HandlerFunc(s.adminDecideCreative)))
}

// Campaign is one ad campaign.
type Campaign struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	AdvertiserKind string    `json:"advertiser_kind"`
	BrandID        *int64    `json:"brand_id"`
	StoreID        *string   `json:"store_id"`
	Product        string    `json:"product"`
	Billing        string    `json:"billing"`
	BidPaise       int64     `json:"bid_paise"`
	BudgetPaise    int64     `json:"budget_paise"`
	DailyCapPaise  int64     `json:"daily_cap_paise"`
	SpentPaise     int64     `json:"spent_paise"`
	CityIDs        []int64   `json:"city_ids"`
	ServiceKeys    []string  `json:"service_keys"`
	CategoryIDs    []int64   `json:"category_ids"`
	TagSlugs       []string  `json:"tag_slugs"`
	Keywords       []string  `json:"keywords"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Status         string    `json:"status"`
	StatusNote     string    `json:"status_note"`
	// Draft keeps a new campaign out of review (input only).
	Draft bool `json:"draft,omitempty"`
}

// campaignColumns are the columns read into Campaign.
const campaignColumns = `id::text, name, advertiser_kind, brand_id, store_id::text, product, billing, bid_paise, budget_paise, daily_cap_paise,
	spent_paise, city_ids, service_keys, category_ids, tag_slugs, keywords, starts_at, ends_at, status, status_note`

// scanCampaign reads one Campaign.
func scanCampaign(row pgx.CollectableRow) (Campaign, error) {
	var c Campaign
	err := row.Scan(&c.ID, &c.Name, &c.AdvertiserKind, &c.BrandID, &c.StoreID, &c.Product, &c.Billing, &c.BidPaise, &c.BudgetPaise,
		&c.DailyCapPaise, &c.SpentPaise, &c.CityIDs, &c.ServiceKeys, &c.CategoryIDs, &c.TagSlugs, &c.Keywords, &c.StartsAt, &c.EndsAt,
		&c.Status, &c.StatusNote)
	return c, err
}

var (
	adProducts = []string{"sponsored_product", "keyword", "store_boost", "basket_suggestion"}
	// billingFor is how each ad product is paid for.
	billingFor = map[string][]string{"sponsored_product": {"cpc"}, "basket_suggestion": {"cpc"},
		"keyword": {"daily"}, "store_boost": {"daily"}}
)

// check validates a campaign (the advertiser is set by the caller).
func (s *Service) check(c *Campaign) error {
	var v httpx.Validator
	c.Name = v.Text("name", c.Name, 2, 60)
	v.Check(slices.Contains(adProducts, c.Product), "product", "sponsored_product, keyword, store_boost or basket_suggestion")
	v.Check(slices.Contains(billingFor[c.Product], c.Billing), "billing", "this ad is paid "+strings.Join(billingFor[c.Product], " or "))
	v.Check(c.Product != "store_boost" || c.AdvertiserKind == "store", "product", "only a store can boost itself")
	v.Check(c.BidPaise > 0 && c.BidPaise <= 100_000_00, "bid_paise", "a price in paise")
	v.Check(c.Billing != "cpc" || c.BidPaise >= s.Settings.Int(promo.SettingCPCFloorPaise), "bid_paise", "at least the minimum bid per click")
	v.Check(c.BudgetPaise >= 0 && c.DailyCapPaise >= 0, "budget_paise", "not negative")
	for i, k := range c.Keywords {
		c.Keywords[i] = strings.ToLower(strings.Join(strings.Fields(k), " "))
		v.Check(len(c.Keywords[i]) >= 2 && len(c.Keywords[i]) <= 40, "keywords", "words of 2 to 40 letters")
	}
	v.Check(c.Product != "keyword" || len(c.Keywords) > 0, "keywords", "name the search words")
	v.Check(len(c.Keywords) <= 20 && len(c.CityIDs) <= 50 && len(c.CategoryIDs) <= 50 && len(c.TagSlugs) <= 20 && len(c.ServiceKeys) <= 30,
		"targeting", "too many targets")
	v.Check(!c.StartsAt.IsZero() && c.EndsAt.After(c.StartsAt) && c.EndsAt.Sub(c.StartsAt) <= 92*24*time.Hour, "ends_at", "up to 92 days after the start")
	if c.CityIDs == nil {
		c.CityIDs = []int64{}
	}
	if c.ServiceKeys == nil {
		c.ServiceKeys = []string{}
	}
	if c.CategoryIDs == nil {
		c.CategoryIDs = []int64{}
	}
	if c.TagSlugs == nil {
		c.TagSlugs = []string{}
	}
	if c.Keywords == nil {
		c.Keywords = []string{}
	}
	return v.Err()
}

// insertCampaign stores a campaign.
func insertCampaign(ctx context.Context, q db.Querier, c Campaign, status, by string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `INSERT INTO ad_campaigns (name, advertiser_kind, brand_id, store_id, product, billing, bid_paise, budget_paise,
		daily_cap_paise, city_ids, service_keys, category_ids, tag_slugs, keywords, starts_at, ends_at, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18) RETURNING id::text`,
		c.Name, c.AdvertiserKind, c.BrandID, c.StoreID, c.Product, c.Billing, c.BidPaise, c.BudgetPaise, c.DailyCapPaise, c.CityIDs, c.ServiceKeys,
		c.CategoryIDs, c.TagSlugs, c.Keywords, c.StartsAt, c.EndsAt, status, by).Scan(&id)
	if db.IsCheckViolation(err) {
		return "", httpx.Unprocessable("bad_campaign", "This ad's product, billing and advertiser do not fit together.")
	}
	if db.IsCode(err, "23503") {
		return "", httpx.Unprocessable("bad_reference", "Unknown brand or store.")
	}
	return id, err
}

// loadCampaign reads one campaign (locked).
func loadCampaign(ctx context.Context, q db.Querier, id string) (Campaign, error) {
	rows, err := q.Query(ctx, `SELECT `+campaignColumns+` FROM ad_campaigns WHERE id::text = $1 FOR UPDATE`, id)
	if err != nil {
		return Campaign{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCampaign)
	if db.IsNoRows(err) {
		return c, httpx.NotFound("Ad campaign not found.")
	}
	return c, err
}

// listCampaigns lists campaigns matching cond ($1 = arg).
func (s *Service) listCampaigns(w http.ResponseWriter, r *http.Request, cond string, arg any) {
	rows, err := s.Pool.Query(r.Context(), `SELECT `+campaignColumns+` FROM ad_campaigns WHERE `+cond+` ORDER BY created_at DESC LIMIT 300`, arg)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanCampaign)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if list == nil {
		list = []Campaign{}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"campaigns": list})
}

// partnerCampaigns lists the store's own ad campaigns.
func (s *Service) partnerCampaigns(w http.ResponseWriter, r *http.Request) {
	s.listCampaigns(w, r, `store_id::text = $1`, auth.MustPrincipal(r).StoreID)
}

// partnerCreateCampaign lets a store advertise (sponsored products, a store boost or the basket
// add-on), paid from its prepaid credit. The admin approves it before it shows.
func (s *Service) partnerCreateCampaign(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var c Campaign
	if err := httpx.DecodeJSON(w, r, &c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c.AdvertiserKind, c.StoreID, c.BrandID = "store", &p.StoreID, nil
	if c.Product == "keyword" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_product", "Stores can buy sponsored products, a store boost or the basket add-on."))
		return
	}
	if err := s.check(&c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	status := "proposed"
	if c.Draft {
		status = "draft"
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.RequireManage(p); err != nil {
			return err
		}
		if err := perms.Require(r.Context(), tx, p, perms.RunAds); err != nil {
			return err
		}
		// A campaign sent for approval commits the store's credit: the owner approves it by code.
		if status == "proposed" {
			if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentAdsCampaign, "", r.Header.Get(perms.ConsentHeader)); err != nil {
				return err
			}
		}
		var err error
		if id, err = insertCampaign(r.Context(), tx, c, status, "user:"+p.ID); err != nil {
			return err
		}
		if c.Product == "store_boost" {
			if _, err := tx.Exec(r.Context(), `INSERT INTO ad_creatives (campaign_id, kind) VALUES ($1, 'store')`, id); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "ad_campaign", EntityID: id, After: c})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "status": status})
}

// partnerStopCampaign pauses, ends or (for a draft) sends one of the store's campaigns.
// Body: {"status":"paused"|"ended"|"proposed"}.
func (s *Service) partnerStopCampaign(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunAds); err != nil {
			return err
		}
		c, err := loadCampaign(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if c.StoreID == nil || *c.StoreID != p.StoreID {
			return httpx.Forbidden("This ad belongs to another advertiser.")
		}
		ok := (req.Status == "paused" && c.Status == "approved") || req.Status == "ended" ||
			(req.Status == "proposed" && (c.Status == "draft" || c.Status == "paused"))
		if !ok {
			return httpx.Conflict("bad_status", "This change is not possible now.")
		}
		// Sending a draft or resuming a paused campaign commits money again: the owner approves it.
		if req.Status == "proposed" {
			if err := perms.RequireOwnerConsent(r.Context(), tx, p, perms.ConsentAdsCampaign, c.ID, r.Header.Get(perms.ConsentHeader)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE ad_campaigns SET status = $2 WHERE id::text = $1`, c.ID, req.Status); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: req.Status, Entity: "ad_campaign", EntityID: c.ID,
			Before: map[string]any{"status": c.Status}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// creativeIn is a creative: a product to promote (screen placements are Studio blocks).
type creativeIn struct {
	Kind      string  `json:"kind"`
	ProductID *string `json:"product_id"`
}

// addCreative stores a creative after checking it belongs to the advertiser.
func addCreative(ctx context.Context, tx pgx.Tx, c Campaign, in creativeIn, status string) (string, error) {
	switch in.Kind {
	case "product":
		if in.ProductID == nil {
			return "", httpx.Unprocessable("bad_creative", "Pick the product.")
		}
		var ok bool
		var err error
		if c.StoreID != nil {
			err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM offers WHERE store_id::text = $1 AND product_id::text = $2 AND is_active)`, *c.StoreID, *in.ProductID).Scan(&ok)
		} else {
			err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM products WHERE id::text = $1 AND brand_id = $2 AND status = 'approved')`, *in.ProductID, *c.BrandID).Scan(&ok)
		}
		if err != nil {
			return "", err
		}
		if !ok {
			return "", httpx.Unprocessable("not_your_product", "Advertise only your own products.")
		}
	default:
		return "", httpx.Unprocessable("bad_creative", "A creative is a product.")
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO ad_creatives (campaign_id, kind, product_id, status) VALUES ($1, $2, $3, $4)
		RETURNING id::text`, c.ID, in.Kind, in.ProductID, status).Scan(&id)
	return id, err
}

// partnerAddCreative adds a product to one of the store's campaigns (reviewed by the admin).
func (s *Service) partnerAddCreative(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in creativeIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.RunAds); err != nil {
			return err
		}
		c, err := loadCampaign(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if c.StoreID == nil || *c.StoreID != p.StoreID {
			return httpx.Forbidden("This ad belongs to another advertiser.")
		}
		if id, err = addCreative(r.Context(), tx, c, in, "proposed"); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "add_creative", Entity: "ad_campaign", EntityID: c.ID,
			After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "proposed"})
}

// adminCampaigns lists campaigns (?status=).
func (s *Service) adminCampaigns(w http.ResponseWriter, r *http.Request) {
	s.listCampaigns(w, r, `($1 = '' OR status = $1)`, r.URL.Query().Get("status"))
}

// adminCreateCampaign creates a brand's (or a store's) campaign for it; approve it to go live.
func (s *Service) adminCreateCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var c Campaign
	if err := httpx.DecodeJSON(w, r, &c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if (c.AdvertiserKind == "brand") != (c.BrandID != nil) || (c.AdvertiserKind == "store") != (c.StoreID != nil) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_advertiser", "Name the brand or the store that pays."))
		return
	}
	if err := s.check(&c); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if c.BrandID != nil {
			var active bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM brand_accounts WHERE brand_id = $1 AND status = 'active')`, *c.BrandID).Scan(&active); err != nil {
				return err
			}
			if !active {
				return httpx.Unprocessable("no_brand_account", "Open the brand's account first.")
			}
		}
		var err error
		if id, err = insertCampaign(r.Context(), tx, c, "draft", "admin:"+a.ID); err != nil {
			return err
		}
		if c.Product == "store_boost" {
			if _, err := tx.Exec(r.Context(), `INSERT INTO ad_creatives (campaign_id, kind, status) VALUES ($1, 'store', 'approved')`, id); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "ad_campaign", EntityID: id, After: c})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "draft"})
}

// adminUpdateCampaign changes a campaign's name, bid, budget, targeting and dates.
func (s *Service) adminUpdateCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in Campaign
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		c, err := loadCampaign(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		in.AdvertiserKind, in.BrandID, in.StoreID, in.Product, in.Billing = c.AdvertiserKind, c.BrandID, c.StoreID, c.Product, c.Billing
		if err := s.check(&in); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE ad_campaigns SET name = $2, bid_paise = $3, budget_paise = $4, daily_cap_paise = $5, city_ids = $6,
			service_keys = $7, category_ids = $8, tag_slugs = $9, keywords = $10, starts_at = $11, ends_at = $12,
			status = CASE WHEN status = 'exhausted' AND ($4 = 0 OR spent_paise < $4) THEN 'approved' ELSE status END WHERE id::text = $1`,
			c.ID, in.Name, in.BidPaise, in.BudgetPaise, in.DailyCapPaise, in.CityIDs, in.ServiceKeys, in.CategoryIDs, in.TagSlugs, in.Keywords,
			in.StartsAt, in.EndsAt); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "ad_campaign", EntityID: c.ID,
			Before: c, After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDecideCampaign approves, rejects, pauses or ends a campaign. Body: {"note":"…"}.
func (s *Service) adminDecideCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	decision := r.PathValue("decision")
	status, ok := map[string]string{"approve": "approved", "reject": "rejected", "pause": "paused", "end": "ended"}[decision]
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("Unknown decision."))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		c, err := loadCampaign(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if status == "approved" && !c.EndsAt.After(s.now()) {
			return httpx.Unprocessable("campaign_over", "This ad's end date has passed.")
		}
		if status == "approved" && c.Product != "store_boost" {
			var ready bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM ad_creatives WHERE campaign_id::text = $1 AND status = 'approved')`, c.ID).Scan(&ready); err != nil {
				return err
			}
			if !ready {
				return httpx.Unprocessable("no_creative", "Approve at least one creative first: an ad with nothing to show is never charged or shown.")
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE ad_campaigns SET status = $2, status_note = $3, decided_by = $4 WHERE id::text = $1`,
			c.ID, status, req.Note, "admin:"+a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: decision, Entity: "ad_campaign", EntityID: c.ID,
			Before: map[string]any{"status": c.Status}, After: map[string]any{"status": status, "note": req.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminAddCreative adds an approved creative to a campaign.
func (s *Service) adminAddCreative(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in creativeIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		c, err := loadCampaign(r.Context(), tx, r.PathValue("id"))
		if err != nil {
			return err
		}
		if id, err = addCreative(r.Context(), tx, c, in, "approved"); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "add_creative", Entity: "ad_campaign", EntityID: c.ID,
			After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "status": "approved"})
}

// adminDecideCreative approves or rejects a creative. Body: {"note":"…"}.
func (s *Service) adminDecideCreative(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	decision := r.PathValue("decision")
	status, ok := map[string]string{"approve": "approved", "reject": "rejected"}[decision]
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("Unknown decision."))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(w, r, &req); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE ad_creatives SET status = $2, status_note = $3, decided_by = $4 WHERE id::text = $1`,
			r.PathValue("id"), status, req.Note, "admin:"+a.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Creative not found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: decision, Entity: "ad_creative",
			EntityID: r.PathValue("id"), After: map[string]any{"note": req.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
