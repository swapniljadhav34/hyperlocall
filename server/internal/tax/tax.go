// Package tax holds the GST rules that are data: the GST rate for each HSN code (longest matching
// prefix wins; for clothes and footwear the rate can step by price), and the thresholds for
// e-invoices and e-way bills. The seller's GST on goods and the platform's GST on its own fees are
// kept apart by the pricing engine; TDS (s.194-O) and TCS (s.52) rates live in the pricing
// configuration. Every rate and threshold is the CA's to confirm. (CA)
package tax

import (
	"context"
	"net/http"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/settings"
)

// init registers the tax settings.
func init() {
	g := "Tax (CA)"
	settings.Register(
		settings.Def{Key: "tax.einvoice_threshold_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "0", Min: 0, Max: 1_000_000_000_000,
			Label: "E-invoice needed above yearly turnover", Help: "A seller whose turnover is above this must issue e-invoices to businesses. 0 = not used yet. (CA)"},
		settings.Def{Key: "tax.eway_bill_threshold_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "5000000", Min: 0, Max: 100_000_000_000,
			Label: "E-way bill needed for goods worth more than", Help: "5000000 paise = ₹50,000 for a consignment moved between places. (CA)"},
		settings.Def{Key: "tax.food_s95", Group: g, Kind: settings.KindBool, Default: "true",
			Label: "Platform pays GST on restaurant food (s.9(5))", Help: "For restaurant food sold through the platform, the platform collects and pays the 5% GST, not the restaurant. (CA)"},
	)
}

// RateFor returns the GST rate (basis points) for an HSN code at a unit price, or nil when no rule
// matches (the product's own rate, or the default goods rate, then applies).
func RateFor(ctx context.Context, q db.Querier, hsn string, unitPricePaise int64) (*int, error) {
	if hsn == "" {
		return nil, nil
	}
	var rate int
	err := q.QueryRow(ctx, `SELECT rate_bp FROM hsn_rates
		WHERE $1 LIKE hsn_prefix || '%' AND (max_unit_price_paise IS NULL OR $2 <= max_unit_price_paise)
		ORDER BY length(hsn_prefix) DESC, max_unit_price_paise NULLS LAST LIMIT 1`, hsn, unitPricePaise).Scan(&rate)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rate, nil
}

// Rate is one GST rule.
type Rate struct {
	ID                int64  `json:"id"`
	HSNPrefix         string `json:"hsn_prefix"`
	MaxUnitPricePaise *int64 `json:"max_unit_price_paise,omitempty"`
	RateBP            int    `json:"rate_bp"`
	Note              string `json:"note"`
}

// Admin serves the console's GST rate table.
type Admin struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks admin sign-in.
	Tokens *auth.Tokens
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
}

// Routes registers the endpoints. Viewing: finance and read-only roles. Changing a rate changes what
// customers pay, so only the owner and finance may.
func (a *Admin) Routes(mux *http.ServeMux) {
	read := perms.AdminRoute(a.Tokens, perms.AdminReadOnly)
	edit := a.Tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("GET /v1/admin/tax/hsn-rates", read(http.HandlerFunc(a.list)))
	mux.Handle("PUT /v1/admin/tax/hsn-rates", edit(http.HandlerFunc(a.save)))
	mux.Handle("DELETE /v1/admin/tax/hsn-rates/{id}", edit(http.HandlerFunc(a.remove)))
}

// list returns every GST rule.
func (a *Admin) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Pool.Query(r.Context(), `SELECT id, hsn_prefix, max_unit_price_paise, rate_bp, note FROM hsn_rates ORDER BY hsn_prefix, max_unit_price_paise NULLS LAST`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rate, error) {
		var x Rate
		return x, row.Scan(&x.ID, &x.HSNPrefix, &x.MaxUnitPricePaise, &x.RateBP, &x.Note)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"rates": list, "note": "Every rate must be confirmed by your CA."})
}

// prefixPattern is an HSN prefix of 2 to 8 digits.
var prefixPattern = regexp.MustCompile(`^[0-9]{2,8}$`)

// save adds or replaces one GST rule (matched by prefix and price step).
func (a *Admin) save(w http.ResponseWriter, r *http.Request) {
	var in Rate
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(prefixPattern.MatchString(in.HSNPrefix), "hsn_prefix", "must be 2 to 8 digits")
	v.Check(in.RateBP >= 0 && in.RateBP <= 4000, "rate_bp", "must be 0 to 4000 basis points")
	v.Check(in.MaxUnitPricePaise == nil || *in.MaxUnitPricePaise > 0, "max_unit_price_paise", "must be above 0 when given")
	note := v.Text("note", in.Note, 0, 200)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		var before *int
		_ = tx.QueryRow(r.Context(), `SELECT rate_bp FROM hsn_rates WHERE hsn_prefix = $1 AND max_unit_price_paise IS NOT DISTINCT FROM $2`,
			in.HSNPrefix, in.MaxUnitPricePaise).Scan(&before)
		if _, err := tx.Exec(r.Context(), `INSERT INTO hsn_rates (hsn_prefix, max_unit_price_paise, rate_bp, note, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (hsn_prefix, max_unit_price_paise) DO UPDATE SET rate_bp = EXCLUDED.rate_bp, note = EXCLUDED.note,
			updated_by = EXCLUDED.updated_by, updated_at = now()`, in.HSNPrefix, in.MaxUnitPricePaise, in.RateBP, note, p.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "set_gst_rate", Entity: "hsn_rate",
			EntityID: in.HSNPrefix, Before: map[string]any{"rate_bp": before}, After: map[string]any{"rate_bp": in.RateBP, "max_unit_price_paise": in.MaxUnitPricePaise}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a.list(w, r)
}

// remove deletes one GST rule.
func (a *Admin) remove(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathInt64(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.MustPrincipal(r)
	err = db.WithTx(r.Context(), a.Pool, func(tx pgx.Tx) error {
		var prefix string
		var rate int
		err := tx.QueryRow(r.Context(), `DELETE FROM hsn_rates WHERE id = $1 RETURNING hsn_prefix, rate_bp`, id).Scan(&prefix, &rate)
		if db.IsNoRows(err) {
			return httpx.NotFound("No such rate.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, a.TrustProxy), Action: "delete_gst_rate", Entity: "hsn_rate",
			EntityID: prefix, Before: map[string]any{"rate_bp": rate, "id": strconv.FormatInt(id, 10)}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
