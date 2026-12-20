package settle

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/settings"
)

// init registers the platform's own invoice details (the owner provides them; until then placeholders show).
func init() {
	g := "Business details"
	settings.Register(
		settings.Def{Key: "platform.legal_name", Group: g, Kind: settings.KindText, Default: "HyperLocall (company name to be set)", MaxLength: 120,
			Label: "Company legal name", Help: "Printed on the platform's invoices. (CA)"},
		settings.Def{Key: "platform.gstin", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z])?$`,
			PatternHelp: "a GSTIN", Label: "Company GSTIN", Help: "(CA)"},
		settings.Def{Key: "platform.address", Group: g, Kind: settings.KindText, Default: "", MaxLength: 300, Label: "Company address", Help: ""},
	)
}

// india is the time zone used for the financial year.
var india = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		return loc
	}
	return time.FixedZone("IST", 5*3600+1800)
}()

// FinancialYear returns the Indian financial year of t, for example "2026-27" (April to March).
func FinancialYear(t time.Time) string {
	t = t.In(india)
	y := t.Year()
	if t.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%d-%02d", y, (y+1)%100)
}

// maxInvoiceNumber is the longest invoice number GST allows (16 characters).
const maxInvoiceNumber = 16

// nextNumber takes the next number of a series in a financial year, for example "G00042/26/000001"
// (series / first year of the FY / running number). The counter row is locked, so numbers have no
// gaps and no repeats, even with many servers. A number longer than 16 characters is refused.
func nextNumber(ctx context.Context, tx pgx.Tx, series, fy string) (string, error) {
	var n int64
	err := tx.QueryRow(ctx, `INSERT INTO invoice_counters (series, fy, last_no) VALUES ($1, $2, 1)
		ON CONFLICT (series, fy) DO UPDATE SET last_no = invoice_counters.last_no + 1 RETURNING last_no`, series, fy).Scan(&n)
	if err != nil {
		return "", err
	}
	number := fmt.Sprintf("%s/%s/%06d", series, fy[2:4], n)
	if len(number) > maxInvoiceNumber {
		return "", fmt.Errorf("invoice number %s is longer than %d characters", number, maxInvoiceNumber)
	}
	return number, nil
}

// storeSeries is a store's goods invoice series: "G" and its five-digit invoice number.
func storeSeries(invoiceNo int64) string { return fmt.Sprintf("G%05d", invoiceNo) }

// invoiceLine is one line of an invoice.
type invoiceLine struct {
	Description  string `json:"description"`
	HSNSAC       string `json:"hsn_sac"`
	Qty          int    `json:"qty"`
	RateBP       int    `json:"gst_rate_bp"`
	TaxablePaise int64  `json:"taxable_paise"`
	TaxPaise     int64  `json:"tax_paise"`
	TotalPaise   int64  `json:"total_paise"`
}

// IssueForOrder issues the seller's goods invoice and the platform's fee invoice for a delivered order
// (once each). Prices include GST (MRP-style), so the taxable value is worked back from each line.
func (s *Service) IssueForOrder(ctx context.Context, tx pgx.Tx, orderID string) error {
	var kind string
	if err := tx.QueryRow(ctx, `SELECT kind FROM orders WHERE id::text = $1`, orderID).Scan(&kind); err != nil {
		return err
	}
	switch kind {
	case "parcel":
		return s.parcelInvoice(ctx, tx, orderID)
	case "scrap":
		// The customer sells scrap to the dealer: no invoice to the customer. The dealer's commission
		// is invoiced with its monthly credits statement. (CA)
		return nil
	}
	var storeID, seller, storeAddr, storeGSTIN, buyerName, buyerGSTIN, serviceKey string
	var invoiceNo int64
	var quote []byte
	if err := tx.QueryRow(ctx, `SELECT o.store_id::text, s.invoice_no, CASE WHEN p.legal_name <> '' THEN p.legal_name ELSE p.display_name END,
		s.address, k.gstin, coalesce(u.name, ''), o.business_gstin, o.quote, o.service_key
		FROM orders o JOIN stores s ON s.id = o.store_id JOIN partners p ON p.id = s.partner_id JOIN partner_kyc k ON k.partner_id = p.id
		JOIN users u ON u.id = o.user_id WHERE o.id::text = $1`, orderID).
		Scan(&storeID, &invoiceNo, &seller, &storeAddr, &storeGSTIN, &buyerName, &buyerGSTIN, &quote, &serviceKey); err != nil {
		return err
	}
	sellerInfo := map[string]string{"name": seller, "address": storeAddr, "gstin": storeGSTIN}
	// Food and essentials invoices carry the seller's FSSAI licence number (FSS (Licensing and
	// Registration) Regulations: the number on every bill and cash memo).
	if catalog.NeedsFSSAI(serviceKey) {
		number, err := catalog.FSSAINumber(ctx, tx, storeID)
		if err != nil {
			return err
		}
		sellerInfo["fssai"] = number
	}
	fy := FinancialYear(time.Now())
	buyer := map[string]string{"name": buyerName, "gstin": buyerGSTIN}
	// The seller's invoice: goods, or the jobs of a booking (with their SAC).
	lineSQL := `SELECT name, hsn, qty, gst_rate_bp, line_paise FROM order_items WHERE order_id::text = $1 AND status IN ('ok','substituted') ORDER BY line_no`
	if kind == "booking" {
		lineSQL = `SELECT name, sac, qty, gst_rate_bp, line_paise FROM booking_items WHERE order_id::text = $1 AND status IN ('ok','approved') ORDER BY line_no`
	}
	// lineSQL is one of the two fixed queries above.
	rows, err := tx.Query(ctx, lineSQL, orderID)
	if err != nil {
		return err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (invoiceLine, error) {
		var l invoiceLine
		err := row.Scan(&l.Description, &l.HSNSAC, &l.Qty, &l.RateBP, &l.TotalPaise)
		return l, err
	})
	if err != nil {
		return err
	}
	// The coupon discount and the basket promotions shown on the bill lower the value on the invoice
	// (spread over the lines by their value, the last line taking what is left). Per-unit promotions
	// are already in the line prices. Coins are paid for by HyperLocall, so they do not lower the
	// seller's value. (CA)
	var bill struct {
		DiscountPaise      int64 `json:"discount_paise"`
		PromoDiscountPaise int64 `json:"promo_discount_paise"`
	}
	_ = json.Unmarshal(quote, &bill)
	spreadDiscount(lines, bill.DiscountPaise+bill.PromoDiscountPaise)
	// A seller without a GSTIN cannot issue a tax invoice: the buyer gets an order summary with no GST.
	kindDoc := "goods"
	if storeGSTIN == "" {
		kindDoc = "order_summary"
	}
	for i := range lines {
		if kindDoc == "order_summary" {
			lines[i].RateBP = 0
		}
		lines[i].TaxablePaise = lines[i].TotalPaise * 10_000 / int64(10_000+lines[i].RateBP)
		lines[i].TaxPaise = lines[i].TotalPaise - lines[i].TaxablePaise
	}
	if err := s.insertInvoice(ctx, tx, kindDoc, storeSeries(invoiceNo), fy, orderID, storeID, sellerInfo, buyer, lines, "", ""); err != nil {
		return err
	}
	// Platform fee invoice, from the platform (delivery and platform fees with their GST).
	var q struct {
		Fees []struct {
			Label       string `json:"label"`
			AmountPaise int64  `json:"amount_paise"`
			Type        string `json:"type"`
			PaidTo      string `json:"paid_to"`
			SAC         string `json:"sac"`
			GSTRateBP   int    `json:"gst_rate_bp"`
		} `json:"fees"`
		Taxes []struct {
			Kind       string `json:"kind"`
			RateBP     int    `json:"rate_bp"`
			TotalPaise int64  `json:"total_paise"`
			SAC        string `json:"sac"`
		} `json:"taxes"`
	}
	_ = json.Unmarshal(quote, &q)
	var feeLines []invoiceLine
	// Bills priced before step 3 have one fee rate and SAC, on the "service" tax line.
	serviceRate, serviceSAC := 0, "996813"
	for _, t := range q.Taxes {
		if t.Kind == "service" {
			serviceRate = t.RateBP
			if t.SAC != "" {
				serviceSAC = t.SAC
			}
		}
	}
	for _, f := range q.Fees {
		// A fee paid straight to the pilot (direct pilot pay) is not HyperLocall's sale. Who invoices
		// the ride under section 9(5) is open (CA).
		if f.AmountPaise > 0 && f.PaidTo != pricing.PaidToPilot {
			rate, sac := serviceRate, serviceSAC
			if f.SAC != "" {
				rate, sac = f.GSTRateBP, f.SAC
			}
			tax := pricing.MulBP(f.AmountPaise, rate)
			feeLines = append(feeLines, invoiceLine{Description: f.Label, HSNSAC: sac, Qty: 1, RateBP: rate, TaxablePaise: f.AmountPaise,
				TaxPaise: tax, TotalPaise: f.AmountPaise + tax})
		}
	}
	if len(feeLines) == 0 {
		return nil
	}
	return s.insertInvoice(ctx, tx, "platform_fees", "PF", fy, orderID, storeID, map[string]string{"name": s.Settings.Text("platform.legal_name"),
		"address": s.Settings.Text("platform.address"), "gstin": s.Settings.Text("platform.gstin")}, buyer, feeLines, "", "")
}

// parcelInvoice issues the platform's own invoice for a delivered parcel: the delivery charge (with
// helpers and stops) and its GST, to the customer who booked it.
func (s *Service) parcelInvoice(ctx context.Context, tx pgx.Tx, orderID string) error {
	var buyerName string
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT coalesce(u.name, ''), o.quote FROM orders o JOIN users u ON u.id = o.user_id WHERE o.id::text = $1`, orderID).
		Scan(&buyerName, &raw); err != nil {
		return err
	}
	var q struct {
		Vehicle       string `json:"vehicle"`
		ChargePaise   int64  `json:"charge_paise"`
		GSTPaise      int64  `json:"gst_paise"`
		RoundingPaise int64  `json:"rounding_paise"`
		Taxes         []struct {
			RateBP int    `json:"rate_bp"`
			SAC    string `json:"sac"`
		} `json:"taxes"`
	}
	if err := json.Unmarshal(raw, &q); err != nil {
		return err
	}
	rate, sac := 0, ""
	if len(q.Taxes) > 0 {
		rate, sac = q.Taxes[0].RateBP, q.Taxes[0].SAC
	}
	taxable := q.ChargePaise + q.RoundingPaise
	line := invoiceLine{Description: "Pickup and delivery (" + strings.ReplaceAll(q.Vehicle, "_", " ") + ")", HSNSAC: sac, Qty: 1, RateBP: rate,
		TaxablePaise: taxable, TaxPaise: q.GSTPaise, TotalPaise: taxable + q.GSTPaise}
	return s.insertInvoice(ctx, tx, "platform_service", "PS", FinancialYear(time.Now()), orderID, "", map[string]string{"name": s.Settings.Text("platform.legal_name"),
		"address": s.Settings.Text("platform.address"), "gstin": s.Settings.Text("platform.gstin")}, map[string]string{"name": buyerName}, []invoiceLine{line}, "", "")
}

// insertInvoice numbers and stores one invoice (an order's goods or fees invoice only once).
func (s *Service) insertInvoice(ctx context.Context, tx pgx.Tx, kind, series, fy, orderID, storeID string, seller, buyer map[string]string, lines []invoiceLine, refersTo, reference string) error {
	if kind != "credit_note" {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM invoices WHERE order_id::text = $1 AND kind = $2)`, orderID, kind).Scan(&exists); err != nil || exists {
			return err
		}
	}
	number, err := nextNumber(ctx, tx, series, fy)
	if err != nil {
		return err
	}
	var taxable, tax, total int64
	for _, l := range lines {
		taxable, tax, total = taxable+l.TaxablePaise, tax+l.TaxPaise, total+l.TotalPaise
	}
	sellerJSON, _ := json.Marshal(seller)
	buyerJSON, _ := json.Marshal(buyer)
	linesJSON, _ := json.Marshal(lines)
	var ref, store, refKey *string
	if refersTo != "" {
		ref = &refersTo
	}
	if reference != "" {
		refKey = &reference // which refund or exchange a credit note belongs to (one each)
	}
	if storeID != "" {
		store = &storeID // the platform's own invoices have no store
	}
	_, err = tx.Exec(ctx, `INSERT INTO invoices (kind, series, fy, number, order_id, store_id, seller, buyer, lines, taxable_paise, tax_paise, total_paise, refers_to, reference)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, kind, series, fy, number, orderID, store, sellerJSON, buyerJSON, linesJSON, taxable, tax, total, ref, refKey)
	return err
}

// CreditNote issues a credit note against an order's goods invoice for a refunded amount (GST
// worked back at the invoice's average rate). (CA) reference names the refund or exchange it is for
// (for example "refund:<id>"): a second call with the same reference issues nothing, so a job that
// runs again can never make a duplicate credit note.
func (s *Service) CreditNote(ctx context.Context, tx pgx.Tx, orderID string, amountPaise int64, reason, reference string) error {
	if reference == "" {
		return errors.New("a credit note needs the reference of its refund or exchange")
	}
	var done bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM invoices WHERE reference = $1)`, reference).Scan(&done); err != nil || done {
		return err
	}
	var invID, series, storeID string
	var seller, buyer []byte
	var taxable, total int64
	err := tx.QueryRow(ctx, `SELECT id::text, series, store_id::text, seller, buyer, taxable_paise, total_paise FROM invoices
		WHERE order_id::text = $1 AND kind IN ('goods','order_summary')`, orderID).
		Scan(&invID, &series, &storeID, &seller, &buyer, &taxable, &total)
	if db.IsNoRows(err) || total == 0 {
		return nil // nothing invoiced yet (the order was not delivered)
	}
	if err != nil {
		return err
	}
	tx2 := amountPaise * taxable / total
	line := invoiceLine{Description: "Credit: " + reason, Qty: 1, TaxablePaise: tx2, TaxPaise: amountPaise - tx2, TotalPaise: amountPaise}
	var sm, bm map[string]string
	_ = json.Unmarshal(seller, &sm)
	_ = json.Unmarshal(buyer, &bm)
	// A store's credit notes use "C" and the store's five digits, so the number stays within 16
	// characters; series from before step 3 keep their old "CN" form.
	cnSeries := "CN" + series
	if strings.HasPrefix(series, "G") && len(series) == 6 {
		cnSeries = "C" + series[1:]
	}
	return s.insertInvoice(ctx, tx, "credit_note", cnSeries, FinancialYear(time.Now()), orderID, storeID, sm, bm, []invoiceLine{line}, invID, reference)
}

// spreadDiscount takes a bill's discount off the invoice lines in proportion to their value; the
// last line takes what is left, so the lines always add up to the bill. A line never goes below 0.
func spreadDiscount(lines []invoiceLine, discountPaise int64) {
	var total int64
	for _, l := range lines {
		total += l.TotalPaise
	}
	if discountPaise <= 0 || total <= 0 {
		return
	}
	discountPaise = min(discountPaise, total)
	var given int64
	for i := range lines {
		share := discountPaise * lines[i].TotalPaise / total
		if i == len(lines)-1 {
			share = discountPaise - given
		}
		share = min(share, lines[i].TotalPaise)
		given += share
		lines[i].TotalPaise -= share
	}
}

// InvoiceRoutes lets a customer list and download their order's invoices.
func (s *Service) InvoiceRoutes(mux *http.ServeMux, tokens *auth.Tokens) {
	c := tokens.Require([]string{auth.KindCustomer})
	mux.Handle("GET /v1/orders/{id}/invoices", c(http.HandlerFunc(s.listInvoices)))
	mux.Handle("GET /v1/invoices/{id}/pdf", c(http.HandlerFunc(s.invoicePDF)))
}

// listInvoices returns the invoices of one of the caller's orders.
func (s *Service) listInvoices(w http.ResponseWriter, r *http.Request) {
	// Someone else's order (or no order) answers 404, like every other order route.
	var mine bool
	if err := s.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM orders WHERE id::text = $1 AND user_id::text = $2)`,
		r.PathValue("id"), auth.MustPrincipal(r).ID).Scan(&mine); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !mine {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT i.id::text, i.kind, i.number, i.total_paise, i.tax_paise, i.issued_at FROM invoices i JOIN orders o ON o.id = i.order_id
		WHERE o.id::text = $1 AND o.user_id::text = $2 ORDER BY i.issued_at`, r.PathValue("id"), auth.MustPrincipal(r).ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, kind, number string
		var total, tax int64
		var at time.Time
		err := row.Scan(&id, &kind, &number, &total, &tax, &at)
		return map[string]any{"id": id, "kind": kind, "number": number, "total_paise": total, "tax_paise": tax, "issued_at": at}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

// invoicePDF returns one of the caller's invoices as a simple PDF.
func (s *Service) invoicePDF(w http.ResponseWriter, r *http.Request) {
	var kind, number string
	var seller, buyer, linesRaw []byte
	var taxable, tax, total int64
	var at time.Time
	err := s.Pool.QueryRow(r.Context(), `SELECT i.kind, i.number, i.seller, i.buyer, i.lines, i.taxable_paise, i.tax_paise, i.total_paise, i.issued_at
		FROM invoices i JOIN orders o ON o.id = i.order_id WHERE i.id::text = $1 AND o.user_id::text = $2`, r.PathValue("id"), auth.MustPrincipal(r).ID).
		Scan(&kind, &number, &seller, &buyer, &linesRaw, &taxable, &tax, &total, &at)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.NotFound("Invoice not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var sm, bm map[string]string
	var lines []invoiceLine
	_ = json.Unmarshal(seller, &sm)
	_ = json.Unmarshal(buyer, &bm)
	_ = json.Unmarshal(linesRaw, &lines)
	title := invoiceTitle(kind)
	text := []string{title, "Number: " + number, "Date: " + at.In(india).Format("02 Jan 2006"), "",
		"Seller: " + sm["name"], sm["address"], "GSTIN: " + sm["gstin"]}
	if sm["fssai"] != "" {
		text = append(text, "FSSAI Lic. No.: "+sm["fssai"])
	}
	text = append(text, "", "Buyer: "+bm["name"])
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

// simplePDF writes a one-page PDF with lines of text (Helvetica). Text is limited to printable ASCII
// so the file is always valid; PDF special characters are escaped.
func simplePDF(lines []string) []byte {
	var content bytes.Buffer
	content.WriteString("BT /F1 11 Tf 50 800 Td 14 TL\n")
	for _, l := range lines {
		var clean strings.Builder
		for _, r := range l {
			switch {
			case r == '(' || r == ')' || r == '\\':
				clean.WriteByte('\\')
				clean.WriteRune(r)
			case r >= 32 && r < 127:
				clean.WriteRune(r)
			case r == '₹':
				clean.WriteString("Rs ")
			default:
				clean.WriteByte('?')
			}
		}
		content.WriteString("(" + clean.String() + ") '\n")
	}
	content.WriteString("ET")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return out.Bytes()
}

// CheckIntegrity runs the nightly money checks and returns the problems found (empty = all well):
// every ledger transaction balances, each store's quick-read balances match its ledger, a paid
// prepaid order's payments match what it records, no refund is above what was paid, and no customer
// has a negative coin balance.
func (s *Service) CheckIntegrity(ctx context.Context) ([]string, error) {
	var problems []string
	checks := []struct {
		label, sql string
	}{
		{"unbalanced ledger transactions", `SELECT count(*) FROM (SELECT txn_id FROM ledger_entries GROUP BY txn_id HAVING sum(amount_paise) <> 0) x`},
		{"stores whose dues differ from the ledger", `SELECT count(*) FROM stores s WHERE s.dues_paise <> coalesce((SELECT sum(amount_paise) FROM ledger_entries WHERE account = 'store:' || s.id || ':dues'), 0)`},
		{"stores whose credits differ from the ledger", `SELECT count(*) FROM stores s WHERE s.credit_paise <> -coalesce((SELECT sum(amount_paise) FROM ledger_entries WHERE account = 'store:' || s.id || ':credit'), 0)`},
		{"pilots whose tokens differ from the ledger", `SELECT count(*) FROM pilots p WHERE p.credit_paise <> -coalesce((SELECT sum(amount_paise) FROM ledger_entries WHERE account = 'pilot:' || p.user_id || ':credit'), 0)`},
		{"token holds still open on finished orders", `SELECT count(*) FROM token_holds h JOIN orders o ON o.id = h.order_id
			WHERE h.status = 'held' AND o.status IN ('delivered','cancelled')`},
		{"paid prepaid orders whose payments do not match", `SELECT count(*) FROM orders o WHERE o.payment_method IN ('upi_store','razorpay','zoho','upi_platform') AND o.paid_paise > 0
			AND o.paid_paise <> coalesce((SELECT sum(amount_paise) FROM payments p WHERE p.order_id = o.id AND p.status = 'paid'), 0)`},
		{"refunds above what was paid", `SELECT count(*) FROM orders WHERE refund_due_paise > paid_paise`},
		{"customers with a negative coin balance", `SELECT count(*) FROM (SELECT user_id FROM coins_entries GROUP BY user_id HAVING sum(delta_paise) < 0) x`},
	}
	for _, c := range checks {
		var n int
		if err := s.Pool.QueryRow(ctx, c.sql).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			problems = append(problems, fmt.Sprintf("%d %s", n, c.label))
		}
	}
	return problems, nil
}

// invoiceTitle is the heading printed on each kind of document.
func invoiceTitle(kind string) string {
	return map[string]string{"goods": "Tax Invoice", "order_summary": "Order Summary (seller not registered for GST; not a tax invoice)",
		"platform_fees": "Tax Invoice (platform services)", "platform_service": "Tax Invoice (delivery service)", "credit_note": "Credit Note",
		"commission": "Tax Invoice (commission and platform fees)", "tokens": "Receipt for prepaid platform tokens (not a tax invoice)",
		"credits_usage": "Statement of credits used"}[kind]
}
