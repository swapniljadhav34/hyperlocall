// Package pricecfg stores the versioned pricing configuration (fees, GST, commission,
// pilot pay) and gives admins draft → simulate → publish → rollback controls.
package pricecfg

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/pricing"
)

// refreshEvery is how often each server re-reads the published config. Publishing on one
// server updates it instantly there and within this time on other servers.
const refreshEvery = 15 * time.Second

// Store gives fast access to the published pricing config.
type Store struct {
	pool *pgxpool.Pool

	mu       sync.RWMutex
	current  *pricing.Config
	version  int64
	loadedAt time.Time
}

// NewStore creates the store and makes sure a published configuration exists
// (a fresh installation gets pricing.Default()).
func NewStore(ctx context.Context, pool *pgxpool.Pool) (*Store, error) {
	s := &Store{pool: pool}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pricing_configs WHERE status = 'published'`).Scan(&count); err != nil {
		return nil, err
	}
	if count == 0 {
		def := pricing.Default()
		raw, _ := json.Marshal(def)
		if _, err := pool.Exec(ctx, `INSERT INTO pricing_configs (status, config, note, published_at)
			VALUES ('published', $1, 'Initial default configuration — review before going live', now())
			ON CONFLICT DO NOTHING`, raw); err != nil {
			return nil, err
		}
	}
	if _, _, err := s.reload(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// reload reads the published config from the database into memory.
func (s *Store) reload(ctx context.Context) (*pricing.Config, int64, error) {
	var raw []byte
	var version int64
	if err := s.pool.QueryRow(ctx, `SELECT version, config FROM pricing_configs WHERE status = 'published'`).Scan(&version, &raw); err != nil {
		return nil, 0, err
	}
	var cfg pricing.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, 0, err
	}
	s.mu.Lock()
	s.current, s.version, s.loadedAt = &cfg, version, time.Now()
	s.mu.Unlock()
	return &cfg, version, nil
}

// Current returns the published config and its version. The returned config must not be modified.
func (s *Store) Current(ctx context.Context) (*pricing.Config, int64, error) {
	s.mu.RLock()
	cfg, v, fresh := s.current, s.version, time.Since(s.loadedAt) < refreshEvery
	s.mu.RUnlock()
	if fresh && cfg != nil {
		return cfg, v, nil
	}
	c, ver, err := s.reload(ctx)
	if err != nil && cfg != nil {
		return cfg, v, nil // keep serving the last good config if the database blips
	}
	return c, ver, err
}

// Get loads any version (for viewing history or simulating a draft).
func (s *Store) Get(ctx context.Context, version int64) (*pricing.Config, string, error) {
	var raw []byte
	var status string
	err := s.pool.QueryRow(ctx, `SELECT config, status FROM pricing_configs WHERE version = $1`, version).Scan(&raw, &status)
	if db.IsNoRows(err) {
		return nil, "", httpx.NotFound("Pricing version not found.")
	}
	if err != nil {
		return nil, "", err
	}
	var cfg pricing.Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, "", err
	}
	return &cfg, status, nil
}

// ---------------------------------------------------------------- admin endpoints

// Admin holds the admin endpoints for pricing.
type Admin struct {
	Store      *Store
	TrustProxy bool
	// Simulate prices a sample order with a given config (provided by the order package,
	// which knows how to turn a store + items into a pricing input).
	Simulate func(ctx context.Context, cfg *pricing.Config, version int64, req SimulateRequest) (*pricing.Quote, error)
}

// Routes registers the pricing admin endpoints. Every admin may view and simulate; finance may
// prepare drafts; publishing (and rolling back) changes what customers pay, which is a money
// decision, so only the owner may do it.
func (a *Admin) Routes(mux *http.ServeMux, tokens *auth.Tokens) {
	view := perms.AdminRoute(tokens, perms.AdminReadOnly)
	edit := tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	publish := tokens.Require([]string{auth.KindAdmin}, auth.RoleOwner)
	mux.Handle("GET /v1/admin/pricing/versions", view(http.HandlerFunc(a.list)))
	mux.Handle("GET /v1/admin/pricing/versions/{version}", view(http.HandlerFunc(a.get)))
	mux.Handle("GET /v1/admin/pricing/default", view(http.HandlerFunc(a.defaults)))
	mux.Handle("POST /v1/admin/pricing/drafts", edit(http.HandlerFunc(a.createDraft)))
	mux.Handle("PUT /v1/admin/pricing/drafts/{version}", edit(http.HandlerFunc(a.updateDraft)))
	mux.Handle("POST /v1/admin/pricing/versions/{version}/publish", publish(http.HandlerFunc(a.publish)))
	mux.Handle("POST /v1/admin/pricing/simulate", view(http.HandlerFunc(a.simulate)))
}

// versionSummary is one row in the version history.
type versionSummary struct {
	Version     int64      `json:"version"`
	Status      string     `json:"status"`
	Note        string     `json:"note"`
	CreatedAt   time.Time  `json:"created_at"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
}

// list shows the version history, newest first.
func (a *Admin) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Store.pool.Query(r.Context(), `SELECT version, status, note, created_at, published_at
		FROM pricing_configs ORDER BY version DESC LIMIT 100`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (versionSummary, error) {
		var v versionSummary
		return v, row.Scan(&v.Version, &v.Status, &v.Note, &v.CreatedAt, &v.PublishedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"versions": list})
}

// pathVersion reads the {version} path value.
func pathVersion(r *http.Request) (int64, error) {
	v, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil || v <= 0 {
		return 0, httpx.BadRequest("invalid_version", "Invalid version number.")
	}
	return v, nil
}

// get returns one version's full config.
func (a *Admin) get(w http.ResponseWriter, r *http.Request) {
	v, err := pathVersion(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cfg, status, err := a.Store.Get(r.Context(), v)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"version": v, "status": status, "config": cfg})
}

// defaults returns the built-in starting configuration (handy for "reset to default").
func (a *Admin) defaults(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"config": pricing.Default()})
}

// draftRequest creates or updates a draft. Either Config or FromVersion must be given.
type draftRequest struct {
	Config      *pricing.Config `json:"config"`
	FromVersion int64           `json:"from_version"`
	Note        string          `json:"note"`
}

// createDraft starts a new draft from a full config or a copy of an existing version.
func (a *Admin) createDraft(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req draftRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cfg := req.Config
	if cfg == nil {
		if req.FromVersion <= 0 {
			httpx.WriteError(w, r, httpx.BadRequest("config_required", "Send a config or a version to copy."))
			return
		}
		src, _, err := a.Store.Get(r.Context(), req.FromVersion)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		cfg = src
	}
	if err := cfg.Validate(); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_config", err.Error()))
		return
	}
	var v httpx.Validator
	note := v.Text("note", req.Note, 0, 300)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	raw, _ := json.Marshal(cfg)
	var version int64
	err := db.WithTx(r.Context(), a.Store.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `INSERT INTO pricing_configs (status, config, note, created_by)
			VALUES ('draft', $1, $2, $3) RETURNING version`, raw, note, p.ID).Scan(&version); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "create_draft", Entity: "pricing_config",
			EntityID: strconv.FormatInt(version, 10), Details: map[string]any{"from_version": req.FromVersion, "note": note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"version": version, "status": "draft"})
}

// updateDraft replaces the config of a draft (published versions can never be edited).
func (a *Admin) updateDraft(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	version, err := pathVersion(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var req draftRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if req.Config == nil {
		httpx.WriteError(w, r, httpx.BadRequest("config_required", "config is required"))
		return
	}
	if err := req.Config.Validate(); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_config", err.Error()))
		return
	}
	var v httpx.Validator
	note := v.Text("note", req.Note, 0, 300)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	raw, _ := json.Marshal(req.Config)
	err = db.WithTx(r.Context(), a.Store.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE pricing_configs SET config = $2, note = $3 WHERE version = $1 AND status = 'draft'`,
			version, raw, note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.Conflict("not_a_draft", "Only drafts can be edited. Create a new draft from this version instead.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "update_draft", Entity: "pricing_config",
			EntityID: strconv.FormatInt(version, 10), Details: map[string]any{"note": note, "config": req.Config}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// publish makes a version live. Publishing an older (archived) version is how a rollback works.
func (a *Admin) publish(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	version, err := pathVersion(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cfg, status, err := a.Store.Get(r.Context(), version)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if status == "published" {
		httpx.WriteError(w, r, httpx.Conflict("already_published", "This version is already live."))
		return
	}
	if err := cfg.Validate(); err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_config", err.Error()))
		return
	}
	err = db.WithTx(r.Context(), a.Store.pool, func(tx pgx.Tx) error {
		var previous int64
		if err := tx.QueryRow(r.Context(), `UPDATE pricing_configs SET status = 'archived' WHERE status = 'published' RETURNING version`).Scan(&previous); err != nil && !db.IsNoRows(err) {
			return err
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pricing_configs SET status = 'published', published_at = now(), published_by = $2
			WHERE version = $1`, version, p.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "publish", Entity: "pricing_config",
			EntityID: strconv.FormatInt(version, 10), Details: map[string]any{"previous_version": previous, "was": status}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, _, err := a.Store.reload(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"version": version, "status": "published"})
}

// SimulateItem is one sample cart line in the simulator.
type SimulateItem struct {
	Name           string `json:"name"`
	UnitPricePaise int64  `json:"unit_price_paise"`
	MRPPaise       int64  `json:"mrp_paise"`
	Qty            int    `json:"qty"`
	GSTRateBP      *int   `json:"gst_rate_bp"`
	CommissionBP   int    `json:"commission_bp"`
}

// SimulateRequest describes a "what would the bill be?" scenario.
type SimulateRequest struct {
	Version           int64           `json:"version"` // 0 = the live version
	StoreID           string          `json:"store_id"`
	Items             []SimulateItem  `json:"items"`
	Tier              string          `json:"tier"`
	PaymentMethod     string          `json:"payment_method"`
	DistanceM         int             `json:"distance_m"`
	TipPaise          int64           `json:"tip_paise"`
	SurgeActive       bool            `json:"surge_active"`
	RainMode          bool            `json:"rain_mode"`
	CustomerStateCode string          `json:"customer_state_code"`
	At                *time.Time      `json:"at"`
	Coupon            *pricing.Coupon `json:"coupon"`
	// Vehicle is the pilot's vehicle for the pilot token fee ("" = bike); Service the store's service.
	Vehicle string `json:"vehicle"`
	Service string `json:"service"`
	Pickup  bool   `json:"pickup"`
}

// SimulateResult is the bill plus what HyperLocall earns on it (G1).
type SimulateResult struct {
	*pricing.Quote
	ShopFeePaise         int64 `json:"shop_fee_paise"`
	PilotTokenFeePaise   int64 `json:"pilot_token_fee_paise"`
	PlatformEarningPaise int64 `json:"platform_earning_paise"`
	GSTOnFeesPaise       int64 `json:"gst_on_fees_paise"`
}

// Earnings works out HyperLocall's earning on a priced order: the shop fee, the pilot's distance
// fee and the customer platform fees (without GST), and the GST added on the token fees.
func Earnings(cfg *pricing.Config, q *pricing.Quote, vehicle string, distanceM int, pickup bool) SimulateResult {
	if vehicle == "" {
		vehicle = "bike"
	}
	res := SimulateResult{Quote: q, ShopFeePaise: q.Settlement.ShopFeePaise}
	if !pickup {
		res.PilotTokenFeePaise = pricing.PilotTokenFee(cfg, vehicle, distanceM, false)
	}
	var platform int64
	for _, f := range q.Fees {
		if f.Type == pricing.FeePlatform || f.Type == pricing.FeeSmallCart {
			platform += f.AmountPaise
		}
	}
	res.GSTOnFeesPaise = pricing.TokenFeeGST(cfg, res.ShopFeePaise) + pricing.TokenFeeGST(cfg, res.PilotTokenFeePaise)
	res.PlatformEarningPaise = res.ShopFeePaise + res.PilotTokenFeePaise + platform
	return res
}

// simulate prices a sample order against the live config or any draft.
func (a *Admin) simulate(w http.ResponseWriter, r *http.Request) {
	var req SimulateRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 50 {
		httpx.WriteError(w, r, httpx.BadRequest("items_required", "Add 1–50 sample items."))
		return
	}
	var cfg *pricing.Config
	var err error
	version := req.Version
	if version == 0 {
		cfg, version, err = a.Store.Current(r.Context())
	} else {
		cfg, _, err = a.Store.Get(r.Context(), version)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	simulate := a.Simulate
	if simulate == nil {
		simulate = DefaultSimulate
	}
	q, err := simulate(r.Context(), cfg, version, req)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Earnings(cfg, q, req.Vehicle, req.DistanceM, req.Pickup))
}

// DefaultSimulate prices a sample order without a real store: a Madhya Pradesh store with GST-inclusive
// prices (the usual grocery case), unless the request says otherwise.
func DefaultSimulate(_ context.Context, cfg *pricing.Config, version int64, req SimulateRequest) (*pricing.Quote, error) {
	items := make([]pricing.Item, 0, len(req.Items))
	for i, it := range req.Items {
		if it.Qty < 1 || it.Qty > 999 || it.UnitPricePaise <= 0 || it.MRPPaise < it.UnitPricePaise {
			return nil, httpx.Unprocessable("bad_item", "Each sample item needs a quantity, a price above 0 and an MRP at least the price.")
		}
		items = append(items, pricing.Item{ItemID: strconv.Itoa(i + 1), Name: it.Name, UnitPricePaise: it.UnitPricePaise,
			MRPPaise: it.MRPPaise, Qty: it.Qty, GSTRateBP: it.GSTRateBP, CommissionBP: it.CommissionBP})
	}
	at := time.Now()
	if req.At != nil {
		at = *req.At
	}
	q, err := pricing.Calculate(pricing.Input{Config: cfg, ConfigVersion: version, Store: pricing.StoreInfo{ID: "simulated", StateCode: "23", TaxInclusive: true, Service: req.Service},
		Pickup: req.Pickup, CustomerStateCode: req.CustomerStateCode, SurgeActive: req.SurgeActive, RainMode: req.RainMode, Items: items, Tier: req.Tier,
		PaymentMethod: req.PaymentMethod, DistanceM: req.DistanceM, Now: at, TipPaise: req.TipPaise, Coupon: req.Coupon})
	if err != nil {
		return nil, httpx.Unprocessable("cannot_price", err.Error())
	}
	return q, nil
}
