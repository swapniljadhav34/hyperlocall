package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/media"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
)

// Service serves the catalogue routes.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Catalog gives categories, their set-up and the visibility rule.
	Catalog *services.Catalog
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Media describes each card's first photo inline (nil: cards carry only image ids).
	Media *media.Service
	// Settings gives the merchandising caps (paid placements per page).
	Settings *settings.Store
	// Sponsor picks paid placements for a list (package ads); nil = none.
	Sponsor func(ctx context.Context, req SponsorRequest) ([]Sponsored, error)
	// TagSearched counts a #tag search for trending tags (counts only, no person); nil = nothing.
	TagSearched func(ctx context.Context, slug string)
}

// Routes registers the endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	partner := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/catalog/lookup", partner(http.HandlerFunc(s.lookup)))
	mux.Handle("POST /v1/partner/products", partner(http.HandlerFunc(s.proposeProduct)))
	mux.Handle("POST /v1/partner/offers", partner(http.HandlerFunc(s.createOffer)))
	mux.Handle("PATCH /v1/partner/offers/{id}", partner(http.HandlerFunc(s.updateOffer)))
	mux.Handle("POST /v1/partner/catalog/import", partner(http.HandlerFunc(s.importSheet)))

	s.searchWordRoutes(mux)
	s.specRoutes(mux)
	edit := perms.AdminRoute(s.Tokens, perms.AdminCatalogEdit)
	mux.Handle("GET /v1/admin/products", edit(http.HandlerFunc(s.adminList)))
	mux.Handle("POST /v1/admin/products", edit(http.HandlerFunc(s.adminCreate)))
	mux.Handle("PATCH /v1/admin/products/{id}", edit(http.HandlerFunc(s.adminUpdate)))
	mux.Handle("GET /v1/admin/products/missing-images", edit(http.HandlerFunc(s.adminMissingImages)))

	mux.HandleFunc("GET /v1/products/{id}", s.productPage)
	mux.HandleFunc("GET /v1/stores/{id}", s.storePage)
	mux.HandleFunc("GET /v1/stores/{id}/products", s.storeProducts)
	mux.HandleFunc("GET /v1/categories/{id}/products", s.categoryProducts)
	mux.HandleFunc("GET /v1/categories/{id}/sorts", s.sortsPage)
	mux.HandleFunc("GET /v1/search", s.search)
	s.wishlistRoutes(mux)
}

// Product is a master product.
type Product struct {
	ID         string `json:"id"`
	CategoryID int64  `json:"category_id"`
	// CategoryName is the category's English name (read-only, for lists and pickers).
	CategoryName string  `json:"category_name"`
	Brand        string  `json:"brand"`
	GTIN         *string `json:"gtin,omitempty"`
	Name         string  `json:"name"`
	UnitLabel    string  `json:"unit_label"`
	WeightG      *int    `json:"weight_g,omitempty"`
	// SoldLoose means the item is weighed at packing (weight_g is one unit as ordered); a lighter
	// weight lowers the price, a heavier one never raises it.
	SoldLoose       bool   `json:"sold_loose"`
	HSNSAC          string `json:"hsn_sac"`
	GSTRateBP       *int   `json:"gst_rate_bp,omitempty"`
	CountryOfOrigin string `json:"country_of_origin"`
	// NetQty is the net quantity as printed on the pack ("500 g", "1 L", "6 pcs"; Legal Metrology).
	NetQty string `json:"net_qty"`
	// Manufacturer is the manufacturer or packer named on the pack.
	Manufacturer string `json:"manufacturer"`
	// VegType is the FSSAI veg mark: veg, non_veg, egg, or na for anything that is not food.
	VegType string `json:"veg_type"`
	// RequiresRx means the product is sold only against a prescription checked by the store's
	// registered pharmacist (set by HyperLocall; always on in categories that need one).
	RequiresRx   bool              `json:"requires_rx"`
	Description  string            `json:"description"`
	SpecTemplate string            `json:"spec_template"`
	Specs        map[string]string `json:"specs"`
	StyleGroup   string            `json:"style_group"`
	Variant      map[string]string `json:"variant"`
	ImageIDs     []string          `json:"image_ids"`
	IsHighValue  bool              `json:"is_high_value"`
	Status       string            `json:"status"`
	StatusNote   string            `json:"status_note"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// productColumns are the columns read into Product (alias p for products, b for brands).
const productColumns = `p.id, p.category_id, coalesce(b.name, ''), p.gtin, p.name, p.unit_label, p.weight_g, p.sold_loose, p.hsn_sac, p.gst_rate_bp,
	p.country_of_origin, p.description, p.spec_template, p.specs, p.style_group, p.variant, p.image_ids, p.is_high_value, p.status, p.status_note, p.updated_at,
	p.net_qty, p.manufacturer, p.veg_type, p.requires_rx, coalesce((SELECT c.name_en FROM categories c WHERE c.id = p.category_id), '')`

// scanProduct reads one Product row.
func scanProduct(row pgx.CollectableRow) (Product, error) {
	var p Product
	err := row.Scan(&p.ID, &p.CategoryID, &p.Brand, &p.GTIN, &p.Name, &p.UnitLabel, &p.WeightG, &p.SoldLoose, &p.HSNSAC, &p.GSTRateBP,
		&p.CountryOfOrigin, &p.Description, &p.SpecTemplate, &p.Specs, &p.StyleGroup, &p.Variant, &p.ImageIDs, &p.IsHighValue, &p.Status, &p.StatusNote, &p.UpdatedAt,
		&p.NetQty, &p.Manufacturer, &p.VegType, &p.RequiresRx, &p.CategoryName)
	return p, err
}

// loadProduct reads one product.
func loadProduct(ctx context.Context, q db.Querier, id string) (Product, error) {
	rows, err := q.Query(ctx, `SELECT `+productColumns+` FROM products p LEFT JOIN brands b ON b.id = p.brand_id WHERE p.id::text = $1`, id)
	if err != nil {
		return Product{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanProduct)
	if db.IsNoRows(err) {
		return p, httpx.NotFound("Product not found.")
	}
	return p, err
}

// productInput is the body for proposing or editing a product. Pointers mean "not sent".
type productInput struct {
	CategoryID      *int64            `json:"category_id"`
	Brand           *string           `json:"brand"`
	GTIN            *string           `json:"gtin"`
	Name            *string           `json:"name"`
	UnitLabel       *string           `json:"unit_label"`
	WeightG         *int              `json:"weight_g"`
	SoldLoose       *bool             `json:"sold_loose"`
	HSNSAC          *string           `json:"hsn_sac"`
	GSTRateBP       *int              `json:"gst_rate_bp"`
	CountryOfOrigin *string           `json:"country_of_origin"`
	NetQty          *string           `json:"net_qty"`
	Manufacturer    *string           `json:"manufacturer"`
	VegType         *string           `json:"veg_type"`
	RequiresRx      *bool             `json:"requires_rx"`
	Description     *string           `json:"description"`
	Specs           map[string]string `json:"specs"`
	StyleGroup      *string           `json:"style_group"`
	Variant         map[string]string `json:"variant"`
	// ImageIDs are the store's own uploaded photos (purpose "product", made into WebP copies at
	// upload) for a proposed product; catalog review approves them with the product. At most 8.
	ImageIDs []string `json:"image_ids"`
}

// hsnPattern is an HSN or SAC code (4 to 8 digits).
var hsnPattern = regexp.MustCompile(`^[0-9]{4,8}$`)

// apply merges input into p and checks it against the category's spec template.
func (s *Service) apply(ctx context.Context, in productInput, p *Product, adminEdit bool) error {
	var v httpx.Validator
	if in.CategoryID != nil {
		p.CategoryID = *in.CategoryID
	}
	cat, ok, err := s.Catalog.CategoryByID(ctx, p.CategoryID)
	if err != nil {
		return err
	}
	v.Check(ok && cat.IsActive, "category_id", "choose an active category")
	if in.Name != nil {
		p.Name = v.Text("name", *in.Name, 2, 160)
	}
	if in.Brand != nil {
		p.Brand = v.Text("brand", *in.Brand, 0, 80)
	}
	if in.GTIN != nil {
		g := strings.TrimSpace(*in.GTIN)
		if g == "" {
			p.GTIN = nil
		} else {
			v.Check(ValidGTIN(g), "gtin", "is not a valid barcode number (check digit)")
			p.GTIN = &g
		}
	}
	if in.UnitLabel != nil {
		p.UnitLabel = v.Text("unit_label", *in.UnitLabel, 0, 40)
	}
	if in.WeightG != nil {
		v.Check(*in.WeightG >= 1 && *in.WeightG <= 2_000_000, "weight_g", "must be 1 to 2000000 grams")
		p.WeightG = in.WeightG
	}
	if in.SoldLoose != nil {
		p.SoldLoose = *in.SoldLoose
	}
	v.Check(!p.SoldLoose || p.WeightG != nil, "weight_g", "is needed for an item sold loose (the weight of one unit as ordered)")
	if in.HSNSAC != nil {
		p.HSNSAC = strings.TrimSpace(*in.HSNSAC)
		v.Check(p.HSNSAC == "" || hsnPattern.MatchString(p.HSNSAC), "hsn_sac", "must be 4 to 8 digits")
	}
	if in.GSTRateBP != nil {
		// The GST rate is the admin's to set (the CA confirms each HSN's rate). (CA)
		v.Check(adminEdit, "gst_rate_bp", "is set by HyperLocall")
		v.Check(*in.GSTRateBP >= 0 && *in.GSTRateBP <= 4000, "gst_rate_bp", "must be 0 to 4000 basis points")
		p.GSTRateBP = in.GSTRateBP
	}
	if in.CountryOfOrigin != nil {
		p.CountryOfOrigin = v.Text("country_of_origin", *in.CountryOfOrigin, 0, 60)
	}
	if in.NetQty != nil {
		p.NetQty = v.Text("net_qty", *in.NetQty, 0, 40)
	}
	if in.Manufacturer != nil {
		p.Manufacturer = v.Text("manufacturer", *in.Manufacturer, 0, 200)
	}
	if in.VegType != nil {
		v.Check(slices.Contains(VegTypes, *in.VegType), "veg_type", "is veg, non_veg, egg or na")
		p.VegType = *in.VegType
	}
	if p.VegType == "" {
		p.VegType = VegNA
	}
	if in.RequiresRx != nil {
		v.Check(adminEdit, "requires_rx", "is set by HyperLocall")
		p.RequiresRx = *in.RequiresRx
	}
	if ok && cat.Config.PrescriptionRequired {
		p.RequiresRx = true
	}
	if in.Description != nil {
		p.Description = v.Text("description", *in.Description, 0, 3000)
	}
	if in.StyleGroup != nil {
		p.StyleGroup = v.Text("style_group", *in.StyleGroup, 0, 60)
	}
	if in.Variant != nil {
		v.Check(len(in.Variant) <= 4, "variant", "at most 4 variant values")
		for k, val := range in.Variant {
			v.Check((k == "size" || k == "colour" || k == "pack" || k == "storage") && len(val) <= 30, "variant", "variant keys are size, colour, pack or storage")
		}
		p.Variant = in.Variant
	}
	if err := v.Err(); err != nil {
		return err
	}
	p.SpecTemplate = cat.Config.SpecTemplate
	specs := p.Specs
	if in.Specs != nil {
		specs = in.Specs
	}
	if specs == nil {
		specs = map[string]string{}
	}
	if p.CountryOfOrigin != "" && p.SpecTemplate != "" {
		specs["country_of_origin"] = p.CountryOfOrigin
	}
	clean, err := CleanSpecs(p.SpecTemplate, specs)
	if err != nil {
		return err
	}
	p.Specs = clean
	if p.Variant == nil {
		p.Variant = map[string]string{}
	}
	return nil
}

// saveProduct writes a product (insert when p.ID is empty) and returns its id.
func saveProduct(ctx context.Context, q db.Querier, p Product, status, proposedBy, actor string) (string, error) {
	var brandID *int64
	if p.Brand != "" {
		var id int64
		if err := q.QueryRow(ctx, `INSERT INTO brands (name) VALUES ($1) ON CONFLICT (lower(name)) DO UPDATE SET name = brands.name RETURNING id`, p.Brand).Scan(&id); err != nil {
			return "", err
		}
		brandID = &id
	}
	specs, _ := json.Marshal(p.Specs)
	variant, _ := json.Marshal(p.Variant)
	var err error
	if p.ID == "" {
		var store *string
		if proposedBy != "" {
			store = &proposedBy
		}
		err = q.QueryRow(ctx, `INSERT INTO products (category_id, brand_id, gtin, name, unit_label, weight_g, hsn_sac, gst_rate_bp, country_of_origin,
			description, spec_template, specs, style_group, variant, status, proposed_by_store, created_by, sold_loose, net_qty, manufacturer, veg_type, requires_rx)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22) RETURNING id::text`,
			p.CategoryID, brandID, p.GTIN, p.Name, p.UnitLabel, p.WeightG, p.HSNSAC, p.GSTRateBP, p.CountryOfOrigin, p.Description,
			p.SpecTemplate, specs, p.StyleGroup, variant, status, store, actor, p.SoldLoose, p.NetQty, p.Manufacturer, vegOr(p.VegType), p.RequiresRx).Scan(&p.ID)
	} else {
		_, err = q.Exec(ctx, `UPDATE products SET category_id=$2, brand_id=$3, gtin=$4, name=$5, unit_label=$6, weight_g=$7, hsn_sac=$8, gst_rate_bp=$9,
			country_of_origin=$10, description=$11, spec_template=$12, specs=$13, style_group=$14, variant=$15, sold_loose=$16,
			net_qty=$17, manufacturer=$18, veg_type=$19, requires_rx=$20, updated_at=now() WHERE id::text = $1`,
			p.ID, p.CategoryID, brandID, p.GTIN, p.Name, p.UnitLabel, p.WeightG, p.HSNSAC, p.GSTRateBP, p.CountryOfOrigin, p.Description,
			p.SpecTemplate, specs, p.StyleGroup, variant, p.SoldLoose, p.NetQty, p.Manufacturer, vegOr(p.VegType), p.RequiresRx)
	}
	if db.IsUniqueViolation(err, "products_gtin_uniq") {
		return "", httpx.Conflict("gtin_exists", "A product with this barcode is already in the catalogue. Add your offer to it instead.")
	}
	return p.ID, err
}

// lookup finds an approved product by barcode (?gtin=), so a store can add its offer to it.
func (s *Service) lookup(w http.ResponseWriter, r *http.Request) {
	gtin := strings.TrimSpace(r.URL.Query().Get("gtin"))
	if !ValidGTIN(gtin) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_gtin", "That barcode number is not valid."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+productColumns+` FROM products p LEFT JOIN brands b ON b.id = p.brand_id
		WHERE p.gtin = $1 AND p.status = 'approved'`, gtin)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanProduct)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(list) == 0 {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"found": true, "product": list[0]})
}

// proposeProduct adds a new product to the master catalogue on behalf of the caller's store. It can
// be sold once HyperLocall approves it.
func (s *Service) proposeProduct(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in productInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.CategoryID == nil || in.Name == nil {
		httpx.WriteError(w, r, httpx.Unprocessable("validation_failed", "category_id and name are required."))
		return
	}
	var prod Product
	if err := s.apply(r.Context(), in, &prod, false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.EditProducts); err != nil {
			return err
		}
		var proposed int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM products WHERE proposed_by_store::text = $1 AND status = 'proposed'`, p.StoreID).Scan(&proposed); err != nil {
			return err
		}
		if proposed >= 500 {
			return httpx.Unprocessable("too_many_proposals", "You have 500 products waiting for review. Please wait for some to be approved.")
		}
		if len(in.ImageIDs) > 8 {
			return httpx.Unprocessable("too_many_photos", "Add up to 8 photos.")
		}
		if err := media.Owned(r.Context(), tx, in.ImageIDs, p); err != nil {
			return httpx.Unprocessable("bad_photo", "Use photos you uploaded from this store.")
		}
		var err error
		id, err = saveProduct(r.Context(), tx, prod, "proposed", p.StoreID, "user:"+p.ID)
		if err == nil && len(in.ImageIDs) > 0 {
			_, err = tx.Exec(r.Context(), `UPDATE products SET image_ids = $2 WHERE id::text = $1`, id, in.ImageIDs)
		}
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, _ := loadProduct(r.Context(), s.Pool, id)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"product": out})
}

// offerInput is the body for adding or changing an offer.
type offerInput struct {
	ProductID     string   `json:"product_id"`
	SKU           *string  `json:"sku"`
	Condition     string   `json:"condition"`
	Grade         string   `json:"grade"`
	BatteryHealth *int     `json:"battery_health"`
	PricePaise    *int64   `json:"price_paise"`
	MRPPaise      *int64   `json:"mrp_paise"`
	MaxPerOrder   *int     `json:"max_per_order"`
	LowStockAt    *int     `json:"low_stock_at"`
	IsActive      *bool    `json:"is_active"`
	InitialStock  int      `json:"initial_stock"`
	BatchCode     string   `json:"batch_code"`
	ExpiresOn     *string  `json:"expires_on"`
	Serials       []string `json:"serials"`
	// ExpiryOrBestBefore is the expiry or best-before date shown on the listing (YYYY-MM-DD; ""
	// clears it, and the earliest batch expiry is shown instead).
	ExpiryOrBestBefore *string `json:"expiry_or_best_before"`
}

// expiryArg checks an expiry_or_best_before value: nil when not sent or cleared.
func expiryArg(v *httpx.Validator, in *string) *string {
	if in == nil || *in == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, *in); err != nil {
		v.Check(false, "expiry_or_best_before", "must look like 2027-03-31")
		return nil
	}
	return in
}

// openBoxMinDiscountBP is how far below MRP a graded item must be priced, by grade (A 12%, B 22%, C 30%).
var openBoxMinDiscountBP = map[string]int64{"A": 1200, "B": 2200, "C": 3000}

// serialPattern is the shape of a serial number or IMEI.
var serialPattern = regexp.MustCompile(`^[A-Za-z0-9\-]{4,40}$`)

// createOffer adds the caller's store's offer on a product, with optional opening stock.
func (s *Service) createOffer(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in offerInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Condition == "" {
		in.Condition = "new"
	}
	var v httpx.Validator
	v.Check(in.PricePaise != nil && *in.PricePaise > 0, "price_paise", "enter the selling price")
	v.Check(in.MRPPaise != nil && in.PricePaise != nil && *in.MRPPaise >= *in.PricePaise, "mrp_paise", "MRP must be at least the price")
	v.Check(in.Condition == "new" || in.Condition == "open_box", "condition", "must be new or open_box")
	v.Check((in.Condition == "new" && in.Grade == "") || (in.Condition == "open_box" && openBoxMinDiscountBP[in.Grade] > 0), "grade", "open-box items need a grade A, B or C")
	v.Check(in.InitialStock >= 0 && in.InitialStock <= 1_000_000, "initial_stock", "must be 0 or more")
	v.Check(len(in.Serials) <= 1000, "serials", "at most 1000 serial numbers at once")
	for _, sn := range in.Serials {
		v.Check(serialPattern.MatchString(sn), "serials", "serial numbers are 4 to 40 letters, digits or dashes")
	}
	if in.Condition == "open_box" {
		if in.BatteryHealth != nil {
			v.Check(*in.BatteryHealth >= minBatteryByGrade[in.Grade] && *in.BatteryHealth <= 100, "battery_health", "is below what this grade allows")
		}
		if in.PricePaise != nil && in.MRPPaise != nil {
			ceiling := *in.MRPPaise - *in.MRPPaise*openBoxMinDiscountBP[in.Grade]/10_000
			v.Check(*in.PricePaise <= ceiling, "price_paise", "an open-box item of this grade must be cheaper (at most "+rupees(ceiling)+")")
		}
		v.Check(len(in.Serials) == in.InitialStock, "serials", "give one serial or IMEI for each open-box unit")
	}
	if in.ExpiresOn != nil && !datePattern.MatchString(*in.ExpiresOn) {
		v.Check(false, "expires_on", "must look like 2027-03-31")
	}
	expiry := expiryArg(&v, in.ExpiryOrBestBefore)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var offerID string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.EditProducts); err != nil {
			return err
		}
		if err := perms.Require(r.Context(), tx, p, perms.EditPrices); err != nil {
			return err
		}
		if in.Condition == "open_box" {
			if err := perms.Require(r.Context(), tx, p, perms.ListOpenBox); err != nil {
				return err
			}
		}
		var status string
		var proposedBy *string
		err := tx.QueryRow(r.Context(), `SELECT status, proposed_by_store::text FROM products WHERE id::text = $1`, in.ProductID).Scan(&status, &proposedBy)
		if db.IsNoRows(err) || status == "rejected" || status == "retired" ||
			(status == "proposed" && (proposedBy == nil || *proposedBy != p.StoreID)) {
			return httpx.NotFound("Product not found.")
		}
		if err != nil {
			return err
		}
		// Food and essentials are listed only by a store with a valid FSSAI licence.
		var serviceKey string
		if err := tx.QueryRow(r.Context(), `SELECT c.service_key FROM products pr JOIN categories c ON c.id = pr.category_id WHERE pr.id::text = $1`,
			in.ProductID).Scan(&serviceKey); err != nil {
			return err
		}
		if err := partners.RequireFSSAIFor(r.Context(), tx, p.StoreID, serviceKey); err != nil {
			return err
		}
		sku := ""
		if in.SKU != nil {
			sku = truncate(*in.SKU, 60)
		}
		maxPer, low := 10, 3
		if in.MaxPerOrder != nil {
			maxPer = *in.MaxPerOrder
		}
		if in.LowStockAt != nil {
			low = *in.LowStockAt
		}
		serial := in.Condition == "open_box" || len(in.Serials) > 0
		err = tx.QueryRow(r.Context(), `INSERT INTO offers (store_id, product_id, sku, condition, grade, battery_health, price_paise, mrp_paise,
			max_per_order, low_stock_at, serial_tracked, expiry_or_best_before) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id::text`,
			p.StoreID, in.ProductID, sku, in.Condition, in.Grade, in.BatteryHealth, *in.PricePaise, *in.MRPPaise, maxPer, low, serial, expiry).Scan(&offerID)
		if db.IsUniqueViolation(err, "") {
			return httpx.Conflict("offer_exists", "Your store already sells this product in this condition. Change that offer instead.")
		}
		if db.IsCheckViolation(err) {
			return httpx.Unprocessable("bad_offer", "Check the quantity limits.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `INSERT INTO stock (offer_id) VALUES ($1)`, offerID); err != nil {
			return err
		}
		for _, sn := range in.Serials {
			imei := ""
			if len(sn) == 15 && strings.Trim(sn, "0123456789") == "" {
				imei = sn
			}
			if _, err := tx.Exec(r.Context(), `INSERT INTO offer_units (offer_id, serial, imei) VALUES ($1, $2, $3)`, offerID, sn, imei); err != nil {
				if db.IsUniqueViolation(err, "") {
					return httpx.Conflict("serial_exists", "Serial or IMEI "+sn+" is already in stock.")
				}
				return err
			}
		}
		if err := inventory.Receive(r.Context(), tx, offerID, in.InitialStock, in.BatchCode, in.ExpiresOn, "opening_stock", "user:"+p.ID); err != nil {
			return err
		}
		return inventory.RecountStore(r.Context(), tx, p.StoreID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"offer_id": offerID})
}

// datePattern is a YYYY-MM-DD date.
var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// updateOffer changes the caller's store's offer. Price and MRP need "change prices"; the rest need
// "add and change products".
func (s *Service) updateOffer(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in offerInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var price, mrp int64
		var maxPer, low int
		var active bool
		var condition, grade string
		err := tx.QueryRow(r.Context(), `SELECT price_paise, mrp_paise, max_per_order, low_stock_at, is_active, condition, grade FROM offers
			WHERE id::text = $1 AND store_id::text = $2 FOR UPDATE`, r.PathValue("id"), p.StoreID).Scan(&price, &mrp, &maxPer, &low, &active, &condition, &grade)
		if db.IsNoRows(err) {
			return httpx.NotFound("This offer is not in your store.")
		}
		if err != nil {
			return err
		}
		before := map[string]any{"price": price, "mrp": mrp, "active": active}
		if in.PricePaise != nil || in.MRPPaise != nil {
			if err := perms.Require(r.Context(), tx, p, perms.EditPrices); err != nil {
				return err
			}
		}
		if in.MaxPerOrder != nil || in.LowStockAt != nil || in.IsActive != nil {
			if err := perms.Require(r.Context(), tx, p, perms.EditProducts); err != nil {
				return err
			}
		}
		if in.PricePaise != nil {
			price = *in.PricePaise
		}
		if in.MRPPaise != nil {
			mrp = *in.MRPPaise
		}
		if in.MaxPerOrder != nil {
			maxPer = *in.MaxPerOrder
		}
		if in.LowStockAt != nil {
			low = *in.LowStockAt
		}
		if in.IsActive != nil {
			active = *in.IsActive
		}
		if price <= 0 || mrp < price || maxPer < 1 || maxPer > 999 || low < 0 || low > 100000 {
			return httpx.Unprocessable("bad_offer", "Price must be above 0 and at most MRP; limits 1 to 999.")
		}
		if condition == "open_box" && price > mrp-mrp*openBoxMinDiscountBP[grade]/10_000 {
			return httpx.Unprocessable("open_box_price", "An open-box item of this grade must be cheaper.")
		}
		if _, err := tx.Exec(r.Context(), `UPDATE offers SET price_paise=$2, mrp_paise=$3, max_per_order=$4, low_stock_at=$5, is_active=$6, updated_at=now()
			WHERE id::text = $1`, r.PathValue("id"), price, mrp, maxPer, low, active); err != nil {
			return err
		}
		if in.ExpiryOrBestBefore != nil {
			var v httpx.Validator
			expiry := expiryArg(&v, in.ExpiryOrBestBefore)
			if err := v.Err(); err != nil {
				return err
			}
			if _, err := tx.Exec(r.Context(), `UPDATE offers SET expiry_or_best_before = $2 WHERE id::text = $1`, r.PathValue("id"), expiry); err != nil {
				return err
			}
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update_offer", Entity: "store",
			EntityID: p.StoreID, Before: before, After: map[string]any{"price": price, "mrp": mrp, "active": active},
			Details: map[string]string{"offer_id": r.PathValue("id")}}); err != nil {
			return err
		}
		return inventory.RecountStore(r.Context(), tx, p.StoreID)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// truncate shortens text to at most n characters.
func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// rupees writes paise as rupees with Indian digit grouping ("₹1,23,456" or "₹45.50").
func rupees(paise int64) string {
	digits := strconv.FormatInt(paise/100, 10)
	if len(digits) > 3 {
		head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		digits = strings.Join(parts, ",") + "," + tail
	}
	if paise%100 == 0 {
		return "₹" + digits
	}
	return fmt.Sprintf("₹%s.%02d", digits, paise%100)
}
