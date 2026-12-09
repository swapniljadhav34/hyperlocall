package settle

// Tax (MASTER_PROMPT 5.20 step 3). Every rate, limit and code here is an admin setting (CA):
//   - section 194-O TDS worked out at delivery from the seller's entity type, PAN and its sales this
//     financial year (the ₹5 lakh exemption for individuals and HUFs with a PAN; a higher rate when
//     there is no PAN), recorded per order and per year;
//   - HyperLocall's monthly commission invoice to each store, and a receipt for prepaid tokens;
//   - CSV exports for the CA: invoices (for GSTR-1), 194-O lines and the trial balance.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/csvsafe"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/settings"
)

// init registers the tax settings of this file.
func init() {
	g := "Tax"
	settings.Register(
		settings.Def{Key: "tax.tds_194o_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "10", Min: 0, Max: 10_000,
			Label: "Section 194-O TDS rate", Help: "On the gross value of each sale through HyperLocall. 10 bp = 0.1%. (CA)"},
		settings.Def{Key: "tax.tds_194o_no_pan_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "500", Min: 0, Max: 10_000,
			Label: "Section 194-O TDS rate when the seller has no PAN", Help: "500 bp = 5%. (CA)"},
		settings.Def{Key: "tax.tds_194o_exempt_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "50000000", Min: 0, Max: 1_000_000_000,
			Label: "194-O exemption for individuals and HUFs with a PAN", Help: "No TDS while their sales this financial year stay at or below this. 50000000 paise = ₹5 lakh. (CA)"},
		settings.Def{Key: "tax.sec95_allow_unregistered", Group: g, Kind: settings.KindBool, Default: "false",
			Label: "Let unregistered providers sell section 9(5) services", Help: "Off: food and home services (those marked 9(5)) can be ordered only from businesses with a GSTIN. On: HyperLocall pays their GST under section 9(5). (CA)"},
		settings.Def{Key: "tax.pilot_fee_gst_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "1800", Min: 0, Max: 2800,
			Label: "GST inside a pilot's dispatch fee", Help: "The dispatch fee taken from a pilot's tokens includes this GST. 1800 bp = 18%. (CA)"},
	)
}

// tdsReason values recorded on each 194-O line.
const (
	tdsRate   = "rate"
	tdsNoPAN  = "no_pan"
	tdsExempt = "exempt"
)

// TDSFor works out section 194-O TDS on one sale: the rate (or the no-PAN rate), or nothing for an
// individual or HUF with a PAN whose sales this year, with this one, stay within the exemption. Once
// the year's sales pass the limit, the whole sale is taxed (CA).
func TDSFor(grossPaise, yearSoFarPaise int64, entityType string, hasPAN bool, rateBP, noPANBP, exemptPaise int64) (tds int64, appliedBP int64, reason string) {
	if grossPaise <= 0 {
		return 0, 0, tdsExempt
	}
	if !hasPAN {
		return pricing.MulBP(grossPaise, int(noPANBP)), noPANBP, tdsNoPAN
	}
	if (entityType == "individual" || entityType == "huf") && yearSoFarPaise+grossPaise <= exemptPaise {
		return 0, 0, tdsExempt
	}
	return pricing.MulBP(grossPaise, int(rateBP)), rateBP, tdsRate
}

// settleTDS records the order's 194-O TDS at delivery and corrects the store's dues for any
// difference from the estimate on the bill. Recorded once per order (the line's key is the order).
//
// It returns the difference posted to the store's dues (TDS now minus the bill's estimate).
func (s *Service) settleTDS(ctx context.Context, tx pgx.Tx, orderID, storeID string, grossPaise, billedTDS int64) (int64, error) {
	var partnerID, entity string
	var hasPAN, done bool
	if err := tx.QueryRow(ctx, `SELECT p.id::text, p.entity_type, coalesce(k.pan_sealed, '') <> '',
			EXISTS (SELECT 1 FROM tds_194o_lines WHERE order_id::text = $2)
		FROM stores s JOIN partners p ON p.id = s.partner_id LEFT JOIN partner_kyc k ON k.partner_id = p.id WHERE s.id::text = $1`, storeID, orderID).
		Scan(&partnerID, &entity, &hasPAN, &done); err != nil || done {
		return 0, err
	}
	fy := FinancialYear(time.Now())
	// Lock the seller's year so two deliveries at once cannot both use the last of the exemption.
	if _, err := tx.Exec(ctx, `INSERT INTO tds_194o_ytd (partner_id, fy) VALUES ($1, $2) ON CONFLICT DO NOTHING`, partnerID, fy); err != nil {
		return 0, err
	}
	var soFar int64
	if err := tx.QueryRow(ctx, `SELECT gross_paise FROM tds_194o_ytd WHERE partner_id::text = $1 AND fy = $2 FOR UPDATE`, partnerID, fy).Scan(&soFar); err != nil {
		return 0, err
	}
	tds, rate, reason := TDSFor(grossPaise, soFar, entity, hasPAN, s.Settings.Int("tax.tds_194o_bp"),
		s.Settings.Int("tax.tds_194o_no_pan_bp"), s.Settings.Int("tax.tds_194o_exempt_paise"))
	if _, err := tx.Exec(ctx, `INSERT INTO tds_194o_lines (order_id, partner_id, fy, gross_paise, rate_bp, tds_paise, reason) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		orderID, partnerID, fy, max(grossPaise, 0), rate, tds, reason); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE tds_194o_ytd SET gross_paise = gross_paise + $3, tds_paise = tds_paise + $4 WHERE partner_id::text = $1 AND fy = $2`,
		partnerID, fy, max(grossPaise, 0), tds); err != nil {
		return 0, err
	}
	diff := tds - billedTDS
	_, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: ledger.StoreDues(storeID), AmountPaise: diff, Memo: "TDS s.194-O worked out at delivery"},
		ledger.Entry{Account: ledger.TDSPayable, AmountPaise: -diff, Memo: "TDS s.194-O worked out at delivery"})
	return diff, err
}

// ---------------------------------------------------------------- B2B documents

// IssueTokenReceipt records a receipt for prepaid tokens bought by a store or a pilot (one per
// payment). Tokens are an advance for HyperLocall's fees; GST is charged when a fee is taken (on the
// store's commission invoice, inside the pilot's dispatch fee), so the receipt shows no GST. (CA)
func (s *Service) IssueTokenReceipt(ctx context.Context, tx pgx.Tx, paymentID, storeID, pilotID string, amountPaise int64) error {
	var buyerName, buyerGSTIN string
	if storeID != "" {
		if err := tx.QueryRow(ctx, `SELECT CASE WHEN p.legal_name <> '' THEN p.legal_name ELSE p.display_name END, coalesce(k.gstin, '')
			FROM stores s JOIN partners p ON p.id = s.partner_id LEFT JOIN partner_kyc k ON k.partner_id = p.id WHERE s.id::text = $1`, storeID).
			Scan(&buyerName, &buyerGSTIN); err != nil {
			return err
		}
	} else if err := tx.QueryRow(ctx, `SELECT coalesce(u.name, '') FROM users u WHERE u.id::text = $1`, pilotID).Scan(&buyerName); err != nil {
		return err
	}
	line := invoiceLine{Description: "Prepaid platform tokens", Qty: 1, TaxablePaise: amountPaise, TotalPaise: amountPaise}
	return s.insertDocument(ctx, tx, document{kind: "tokens", series: "PT", storeID: storeID, pilotID: pilotID, reference: "tokens:" + paymentID,
		seller: s.platformParty(), buyer: map[string]string{"name": buyerName, "gstin": buyerGSTIN}, lines: []invoiceLine{line}})
}

// platformParty is HyperLocall as the seller on its own documents.
func (s *Service) platformParty() map[string]string {
	return map[string]string{"name": s.Settings.Text("platform.legal_name"), "address": s.Settings.Text("platform.address"), "gstin": s.Settings.Text("platform.gstin")}
}

// periodPattern is a calendar month, e.g. 2026-11.
var periodPattern = regexp.MustCompile(`^20[0-9]{2}-(0[1-9]|1[0-2])$`)

// IssueCommissionInvoices issues HyperLocall's invoice to every store for its commission and fixed
// fees on the orders delivered in one month (India time). Each store gets one invoice per month;
// running it again issues nothing new. Returns how many invoices were issued.
func (s *Service) IssueCommissionInvoices(ctx context.Context, period string) (int, error) {
	if !periodPattern.MatchString(period) {
		return 0, httpx.Unprocessable("bad_period", "Period is a month like 2026-11.")
	}
	start, _ := time.ParseInLocation("2006-01", period, india)
	end := start.AddDate(0, 1, 0)
	if end.After(time.Now()) {
		return 0, httpx.Unprocessable("month_not_over", "Invoice a month only after it has ended.")
	}
	type storeSum struct {
		StoreID, Name, GSTIN, Address string
		Taxable, Tax                  int64
	}
	rows, err := s.Pool.Query(ctx, `SELECT s.id::text, CASE WHEN p.legal_name <> '' THEN p.legal_name ELSE p.display_name END, coalesce(k.gstin, ''), s.address,
			sum(coalesce((o.quote->'settlement'->>'commission_paise')::bigint, 0) + coalesce((o.quote->'settlement'->>'fixed_fee_paise')::bigint, 0)),
			sum(coalesce((o.quote->'settlement'->>'commission_gst_paise')::bigint, 0))
		FROM orders o JOIN stores s ON s.id = o.store_id JOIN partners p ON p.id = s.partner_id LEFT JOIN partner_kyc k ON k.partner_id = p.id
		WHERE o.delivered_at >= $1 AND o.delivered_at < $2 AND o.store_id IS NOT NULL
		GROUP BY s.id, p.legal_name, p.display_name, k.gstin, s.address ORDER BY s.id`, start, end)
	if err != nil {
		return 0, err
	}
	sums, err := pgx.CollectRows(rows, pgx.RowToStructByPos[storeSum])
	if err != nil {
		return 0, err
	}
	sac := "998599"
	if s.Pricing != nil {
		if cfg, _, err := s.Pricing.Current(ctx); err == nil && cfg.Tax.CommissionSAC != "" {
			sac = cfg.Tax.CommissionSAC
		}
	}
	issued := 0
	for _, x := range sums {
		if x.Taxable <= 0 {
			continue
		}
		rate := int((x.Tax*10_000 + x.Taxable/2) / x.Taxable) // the rate the bills used
		line := invoiceLine{Description: "Commission and platform fees, " + period, HSNSAC: sac, Qty: 1, RateBP: rate,
			TaxablePaise: x.Taxable, TaxPaise: x.Tax, TotalPaise: x.Taxable + x.Tax}
		err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
			var exists bool
			ref := "commission:" + x.StoreID + ":" + period
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM invoices WHERE reference = $1)`, ref).Scan(&exists); err != nil || exists {
				return err
			}
			issued++
			return s.insertDocument(ctx, tx, document{kind: "commission", series: "PC", storeID: x.StoreID, reference: ref,
				fy: FinancialYear(end.Add(-time.Minute)), seller: s.platformParty(),
				buyer: map[string]string{"name": x.Name, "gstin": x.GSTIN, "address": x.Address}, lines: []invoiceLine{line}})
		})
		if err != nil {
			return issued, err
		}
	}
	return issued, nil
}

// document is one invoice-like document to store.
type document struct {
	kind, series, fy, orderID, storeID, pilotID, reference string
	seller, buyer                                          map[string]string
	lines                                                  []invoiceLine
}

// insertDocument numbers and stores a document that is not tied to one order (commission, tokens).
func (s *Service) insertDocument(ctx context.Context, tx pgx.Tx, d document) error {
	if d.fy == "" {
		d.fy = FinancialYear(time.Now())
	}
	number, err := nextNumber(ctx, tx, d.series, d.fy)
	if err != nil {
		return err
	}
	var taxable, tax, total int64
	for _, l := range d.lines {
		taxable, tax, total = taxable+l.TaxablePaise, tax+l.TaxPaise, total+l.TotalPaise
	}
	sellerJSON, _ := json.Marshal(d.seller)
	buyerJSON, _ := json.Marshal(d.buyer)
	linesJSON, _ := json.Marshal(d.lines)
	_, err = tx.Exec(ctx, `INSERT INTO invoices (kind, series, fy, number, order_id, store_id, pilot_id, seller, buyer, lines, taxable_paise, tax_paise, total_paise, reference)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, NULLIF($6, '')::uuid, NULLIF($7, '')::uuid, $8, $9, $10, $11, $12, $13, $14)`,
		d.kind, d.series, d.fy, number, d.orderID, d.storeID, d.pilotID, sellerJSON, buyerJSON, linesJSON, taxable, tax, total, d.reference)
	return err
}

// ---------------------------------------------------------------- endpoints

// TaxRoutes registers the finance exports, the commission run, and the store's and pilot's own
// documents.
func (s *Service) TaxRoutes(mux *http.ServeMux, tokens *auth.Tokens) {
	finance := tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("POST /v1/admin/invoices/commission", finance(http.HandlerFunc(s.runCommission)))
	mux.Handle("GET /v1/admin/exports", finance(http.HandlerFunc(s.exportHistory)))
	mux.Handle("GET /v1/admin/exports/{name}", finance(http.HandlerFunc(s.export)))
	partner := tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/invoices", partner(http.HandlerFunc(s.partnerDocs)))
	mux.Handle("GET /v1/partner/invoices/{id}/pdf", partner(http.HandlerFunc(s.partnerDocPDF)))
	pilot := tokens.Require([]string{auth.KindPilot})
	mux.Handle("GET /v1/pilot/invoices", pilot(http.HandlerFunc(s.pilotDocs)))
	mux.Handle("GET /v1/pilot/invoices/{id}/pdf", pilot(http.HandlerFunc(s.pilotDocPDF)))
}

// runCommission issues the month's commission invoices. Body: {"period":"2026-11"}.
func (s *Service) runCommission(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Period string `json:"period"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	n, err := s.IssueCommissionInvoices(r.Context(), req.Period)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_ = audit.Log(r.Context(), s.Pool, audit.Entry{Actor: p.Actor(), Action: "issue", Entity: "commission_invoices", EntityID: req.Period,
		Details: map[string]int{"issued": n}})
	httpx.WriteJSON(w, http.StatusOK, map[string]int{"issued": n})
}

// exportNames are the finance exports, in the order the console lists them.
var exportNames = []string{"gstr1", "tds-194o", "trial-balance"}

// exportHistory returns, for each finance export, when it was last downloaded, by whom and for which
// dates (from the audit log).
func (s *Service) exportHistory(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT DISTINCT ON (l.entity_id) l.entity_id, coalesce(nullif(a.name, ''), a.email, l.actor_type),
		coalesce(l.details->>'from', ''), coalesce(l.details->>'to', ''), l.created_at
		FROM audit_log l LEFT JOIN admin_users a ON a.id::text = l.actor_id
		WHERE l.entity = 'export' ORDER BY l.entity_id, l.id DESC`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	last := map[string]map[string]any{}
	err = func() error {
		defer rows.Close()
		for rows.Next() {
			var name, by, from, to string
			var at time.Time
			if err := rows.Scan(&name, &by, &from, &to, &at); err != nil {
				return err
			}
			last[name] = map[string]any{"by": by, "from": from, "to": to, "at": at}
		}
		return rows.Err()
	}()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(exportNames))
	for _, n := range exportNames {
		out = append(out, map[string]any{"name": n, "last": last[n]})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"exports": out})
}

// docList answers a list of documents for one owner column (store_id or pilot_id).
func (s *Service) docList(w http.ResponseWriter, r *http.Request, column, id string) {
	rows, err := s.Pool.Query(r.Context(), `SELECT id::text, kind, number, taxable_paise, tax_paise, total_paise, issued_at FROM invoices
		WHERE `+column+`::text = $1 AND kind IN ('commission','tokens') ORDER BY issued_at DESC LIMIT 200`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var docID, kind, number string
		var taxable, tax, total int64
		var at time.Time
		err := row.Scan(&docID, &kind, &number, &taxable, &tax, &total, &at)
		return map[string]any{"id": docID, "kind": kind, "number": number, "taxable_paise": taxable, "tax_paise": tax, "total_paise": total, "issued_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

// partnerDocs lists the caller's store's commission invoices and token receipts.
func (s *Service) partnerDocs(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
		return
	}
	s.docList(w, r, "store_id", p.StoreID)
}

// pilotDocs lists the calling pilot's token receipts.
func (s *Service) pilotDocs(w http.ResponseWriter, r *http.Request) {
	s.docList(w, r, "pilot_id", auth.MustPrincipal(r).ID)
}

// partnerDocPDF returns one of the store's own documents as a PDF.
func (s *Service) partnerDocPDF(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Choose a store first."))
		return
	}
	s.ownedPDF(w, r, "store_id", p.StoreID)
}

// pilotDocPDF returns one of the pilot's own documents as a PDF.
func (s *Service) pilotDocPDF(w http.ResponseWriter, r *http.Request) {
	s.ownedPDF(w, r, "pilot_id", auth.MustPrincipal(r).ID)
}

// ownedPDF writes a commission invoice or token receipt that belongs to the caller (else 404).
func (s *Service) ownedPDF(w http.ResponseWriter, r *http.Request, column, ownerID string) {
	var kind, number string
	var seller, buyer, linesRaw []byte
	var taxable, tax, total int64
	var at time.Time
	err := s.Pool.QueryRow(r.Context(), `SELECT kind, number, seller, buyer, lines, taxable_paise, tax_paise, total_paise, issued_at FROM invoices
		WHERE id::text = $1 AND `+column+`::text = $2 AND kind IN ('commission','tokens')`, r.PathValue("id"), ownerID).
		Scan(&kind, &number, &seller, &buyer, &linesRaw, &taxable, &tax, &total, &at)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Invoice not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeInvoicePDF(w, kind, number, seller, buyer, linesRaw, taxable, tax, total, at)
}

// writeInvoicePDF renders a stored document as a simple PDF download.
func writeInvoicePDF(w http.ResponseWriter, kind, number string, seller, buyer, linesRaw []byte, taxable, tax, total int64, at time.Time) {
	var sm, bm map[string]string
	var lines []invoiceLine
	_ = json.Unmarshal(seller, &sm)
	_ = json.Unmarshal(buyer, &bm)
	_ = json.Unmarshal(linesRaw, &lines)
	text := []string{invoiceTitle(kind), "Number: " + number, "Date: " + at.In(india).Format("02 Jan 2006"), "",
		"Seller: " + sm["name"], sm["address"], "GSTIN: " + sm["gstin"], "", "Buyer: " + bm["name"]}
	if bm["gstin"] != "" {
		text = append(text, "Buyer GSTIN: "+bm["gstin"])
	}
	text = append(text, "")
	for _, l := range lines {
		text = append(text, fmt.Sprintf("%s  x%d  HSN/SAC %s  GST %d.%02d%%  Rs %s", l.Description, l.Qty, l.HSNSAC, l.RateBP/100, l.RateBP%100, rupeesText(l.TotalPaise)))
	}
	text = append(text, "", "Taxable value: Rs "+rupeesText(taxable), "GST: Rs "+rupeesText(tax), "Total: Rs "+rupeesText(total))
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(number, "/", "-")+`.pdf"`)
	_, _ = w.Write(simplePDF(text))
}

// export writes a CSV for the CA: invoices (GSTR-1 working), tds-194o, or trial-balance. Query:
// from and to are dates (YYYY-MM-DD, India time; to is inclusive). At most 400 days at once.
func (s *Service) export(w http.ResponseWriter, r *http.Request) {
	from, err1 := time.ParseInLocation("2006-01-02", r.URL.Query().Get("from"), india)
	to, err2 := time.ParseInLocation("2006-01-02", r.URL.Query().Get("to"), india)
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 400*24*time.Hour {
		httpx.WriteError(w, r, httpx.BadRequest("bad_dates", "Give from and to as YYYY-MM-DD, at most 400 days apart."))
		return
	}
	to = to.AddDate(0, 0, 1) // inclusive
	var header []string
	var query string
	switch r.PathValue("name") {
	case "gstr1":
		header = []string{"number", "date", "kind", "seller_name", "seller_gstin", "buyer_name", "buyer_gstin", "taxable_paise", "tax_paise", "total_paise", "refers_to"}
		query = `SELECT i.number, to_char(i.issued_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD'), i.kind, coalesce(i.seller->>'name', ''), coalesce(i.seller->>'gstin', ''),
			coalesce(i.buyer->>'name', ''), coalesce(i.buyer->>'gstin', ''), i.taxable_paise::text, i.tax_paise::text, i.total_paise::text,
			coalesce((SELECT x.number FROM invoices x WHERE x.id = i.refers_to), '')
			FROM invoices i WHERE i.issued_at >= $1 AND i.issued_at < $2 ORDER BY i.issued_at, i.number`
	case "tds-194o":
		header = []string{"order_code", "date", "seller", "entity_type", "pan_hint", "fy", "gross_paise", "rate_bp", "tds_paise", "reason"}
		query = `SELECT o.code, to_char(t.created_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD'), CASE WHEN p.legal_name <> '' THEN p.legal_name ELSE p.display_name END,
			p.entity_type, coalesce(k.pan_hint, ''), t.fy, t.gross_paise::text, t.rate_bp::text, t.tds_paise::text, t.reason
			FROM tds_194o_lines t JOIN orders o ON o.id = t.order_id JOIN partners p ON p.id = t.partner_id LEFT JOIN partner_kyc k ON k.partner_id = p.id
			WHERE t.created_at >= $1 AND t.created_at < $2 ORDER BY t.created_at`
	case "trial-balance":
		// Debit and credit totals of every account for entries in the period (both shown as positive
		// numbers, so no cell starts with a minus sign).
		header = []string{"account", "debit_paise", "credit_paise"}
		query = `SELECT account, sum(greatest(amount_paise, 0))::text, (-sum(least(amount_paise, 0)))::text
			FROM ledger_entries WHERE created_at >= $1 AND created_at < $2 GROUP BY account ORDER BY account`
	default:
		httpx.WriteError(w, r, httpx.NotFound("No such export."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), query, from, to)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	// Every download is logged, so the console can show when each export was last taken and by whom.
	p := auth.MustPrincipal(r)
	_ = audit.Log(r.Context(), s.Pool, audit.Entry{Actor: p.Actor(), Action: "download", Entity: "export", EntityID: r.PathValue("name"),
		Details: map[string]string{"from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02")}})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+r.PathValue("name")+"-"+from.Format("20060102")+`.csv"`)
	out := csvsafe.NewWriter(w) // cells that could run as a spreadsheet formula are disarmed
	_ = out.Write(header)
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			return
		}
		rec := make([]string, len(vals))
		for i, v := range vals {
			rec[i] = fmt.Sprint(v)
		}
		_ = out.Write(rec)
	}
	out.Flush()
}
