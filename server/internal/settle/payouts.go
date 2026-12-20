package settle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/csvsafe"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/storerefunds"
)

// init registers the payout settings.
func init() {
	g := "Payouts and refunds"
	settings.Register(
		settings.Def{Key: "payouts.provider", Group: g, Kind: settings.KindChoice, Default: "fake", Options: []string{"fake", "bank_file"},
			NotInProduction: []string{"fake"},
			Label:           "How payouts reach the bank", Help: "bank_file: export a file to upload in net banking (no fees), then mark it sent. fake: pretend money (tests)."},
		settings.Def{Key: "payouts.min_pilot_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "10000", Min: 100, Max: 10_000_000,
			Label: "Smallest pilot payout", Help: "10000 paise = ₹100."},
		settings.Def{Key: "payouts.four_eyes_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "500000", Min: 0, Max: 1_000_000_000,
			Label: "Second approval needed above", Help: "A payout above this needs a second admin to approve it. 500000 paise = ₹5,000."},
	)
}

// Payouts serves the console's payouts and runs automatic refunds.
type Payouts struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the payout settings.
	Settings *settings.Store
	// Box opens sealed UPI IDs.
	Box *secretbox.Box
	// RefundGateway refunds card payments (Razorpay); nil when cards are not set up.
	RefundGateway RefundGateway
	// ZohoRefunds refunds Zoho Payments payments; nil when Zoho is not wired.
	ZohoRefunds RefundGateway
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// StoreRefunds turns a direct order's refund due into a refund the store owes (nil: none).
	StoreRefunds *storerefunds.Service
	// Invoices issues credit notes for refunds of invoiced orders.
	Invoices *Service
}

// RefundGateway is what a refund needs from the card gateway. receipt is our own card-refund id: the
// gateway stores it with the refund, so after a crash FindRefund can tell whether an earlier attempt
// already went through (and the refund is never sent twice).
type RefundGateway interface {
	// Refund returns amountPaise of a captured payment and gives the gateway's refund id.
	Refund(ctx context.Context, paymentID string, amountPaise int64, receipt string) (string, error)
	// FindRefund looks for a refund of the payment made with this receipt.
	FindRefund(ctx context.Context, paymentID, receipt string) (refundID string, found bool, err error)
}

// MakeRefunds turns orders whose refund is due into refunds: card payments are refunded through the
// gateway; direct-UPI and cash orders are paid from the platform's bank to the payer's UPI ID or the
// refund UPI ID the customer entered (the store's dues carry the amount, since the store received the
// money). Orders without a destination wait for the customer to enter one. Returns refunds made.
//
// The gateway is never called inside a database transaction: a card refund is first recorded and
// claimed (one transaction), then sent, then marked sent with its ledger entries (a second one).
func (p *Payouts) MakeRefunds(ctx context.Context) (int, error) {
	// With direct pay HyperLocall never refunds: what a direct order still has due becomes a refund the
	// store owes the customer (package storerefunds). This catches any path that set a due.
	if p.StoreRefunds != nil {
		rows, err := p.Pool.Query(ctx, `SELECT o.id::text, o.status FROM orders o WHERE o.direct_pilot_pay AND o.payment_status = 'refund_due' AND o.refund_due_paise > 0
			AND o.store_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM payments x WHERE x.order_id = o.id AND x.status = 'paid' AND x.provider IN ('razorpay','zoho'))
			LIMIT 200`)
		if err != nil {
			return 0, err
		}
		type due struct{ id, status string }
		dues, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var d due
			return d, row.Scan(&d.id, &d.status)
		})
		if err != nil {
			return 0, err
		}
		for _, d := range dues {
			reason := storerefunds.ReasonOther
			if d.status == "cancelled" {
				reason = storerefunds.ReasonCancelled
			}
			if err := db.WithTx(ctx, p.Pool, func(tx pgx.Tx) error { return p.StoreRefunds.FromDue(ctx, tx, d.id, "", reason) }); err != nil {
				slog.WarnContext(ctx, "store refund not recorded yet", "order", d.id, "err", err)
			}
		}
	}
	// The platform refunds what it holds: orders it collected for (no direct pay), money taken online
	// (always the platform's, even with direct pilot pay) and platform services with no shop.
	rows, err := p.Pool.Query(ctx, `SELECT o.id::text FROM orders o WHERE o.payment_status = 'refund_due' AND o.refund_due_paise > 0
		AND (NOT o.direct_pilot_pay OR o.store_id IS NULL
		  OR EXISTS (SELECT 1 FROM payments g WHERE g.order_id = o.id AND g.status = 'paid' AND g.provider IN ('razorpay','zoho')))
		AND NOT EXISTS (SELECT 1 FROM payouts x WHERE x.order_id = o.id AND x.kind = 'customer_refund' AND x.status NOT IN ('cancelled','failed')) LIMIT 200`)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		var card *cardRefund
		made := false
		err := db.WithTx(ctx, p.Pool, func(tx pgx.Tx) error {
			var err error
			card, made, err = p.prepareRefund(ctx, tx, id)
			return err
		})
		if err == nil && card != nil {
			made, err = p.sendCardRefund(ctx, card)
		}
		if err != nil {
			slog.WarnContext(ctx, "refund not made yet", "order", id, "err", err)
			continue
		}
		if made {
			n++
		}
	}
	return n, nil
}

// cardRefund is one claimed card refund, ready to send to the gateway.
type cardRefund struct {
	// ID is our card-refund id (also the receipt sent to the gateway).
	ID string
	// OrderID and StoreID say whose refund it is.
	OrderID, StoreID string
	// PaymentID is the gateway's payment to refund.
	PaymentID string
	// Provider is the gateway that took the money (razorpay or zoho).
	Provider string
	// AmountPaise is how much to return.
	AmountPaise int64
	// Attempt counts tries, this one included.
	Attempt int
}

// prepareRefund does the database part of one order's refund inside tx. For a UPI or cash order it
// makes the payout (when the customer's UPI ID is known) and its credit note. For a card order it
// records the refund once, issues its credit note once, and claims it for this worker; the caller then
// sends it. made reports a finished UPI payout.
func (p *Payouts) prepareRefund(ctx context.Context, tx pgx.Tx, orderID string) (card *cardRefund, made bool, err error) {
	var storeID, userID string
	var amount int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(store_id::text, ''), user_id::text, refund_due_paise FROM orders WHERE id::text = $1 AND payment_status = 'refund_due' FOR UPDATE`,
		orderID).Scan(&storeID, &userID, &amount); err != nil {
		if db.IsNoRows(err) {
			return nil, false, nil // refunded meanwhile
		}
		return nil, false, err
	}
	var provider, payerSealed string
	var gatewayPayment *string
	_ = tx.QueryRow(ctx, `SELECT provider, payer_vpa_sealed, gateway_payment_id FROM payments WHERE order_id::text = $1 AND status = 'paid' LIMIT 1`, orderID).
		Scan(&provider, &payerSealed, &gatewayPayment)
	if (provider == "razorpay" || provider == "zoho") && gatewayPayment != nil {
		return p.claimCardRefund(ctx, tx, orderID, storeID, provider, *gatewayPayment, amount)
	}
	// Who owes the refund: the store, which received the money (goods paid straight to it), or the
	// platform for its own services (a parcel paid in advance).
	owedBy, memo := ledger.StoreDues(storeID), "refund the store owes"
	if storeID == "" {
		owedBy, memo = ledger.Unearned, "refund of a platform service paid in advance"
	}
	// To the source if the bank told us the payer's UPI ID, else to the customer's refund UPI ID.
	// Nothing at all is written while we wait for the customer to enter one (no credit note either).
	sealed, hint := payerSealed, "the UPI ID you paid from"
	if sealed == "" {
		if err := tx.QueryRow(ctx, `SELECT vpa_sealed, vpa_hint FROM refund_destinations WHERE order_id::text = $1`, orderID).Scan(&sealed, &hint); err != nil {
			return nil, false, nil // waiting for the customer to enter a refund UPI ID
		}
	}
	if _, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: owedBy, AmountPaise: amount, Memo: memo},
		ledger.Entry{Account: ledger.CustomerRefunds, AmountPaise: -amount, Memo: "refund owed to the customer"}); err != nil {
		return nil, false, err
	}
	second := amount > p.Settings.Int("payouts.four_eyes_paise")
	status, approvedBy := "approved", "auto:below-threshold" // small refunds need no second person
	if second {
		status, approvedBy = "requested", ""
	}
	var payoutID string
	if err := tx.QueryRow(ctx, `INSERT INTO payouts (kind, beneficiary_id, order_id, amount_paise, vpa_sealed, vpa_hint, status, needs_second_approval, requested_by, approved_by)
		VALUES ('customer_refund', $1, $2, $3, $4, $5, $6, $7, 'system', $8) RETURNING id::text`, userID, orderID, amount, sealed, hint, status, second, approvedBy).
		Scan(&payoutID); err != nil {
		return nil, false, err
	}
	if p.Invoices != nil {
		if err := p.Invoices.CreditNote(ctx, tx, orderID, amount, "refund", "refund:"+payoutID); err != nil {
			return nil, false, err
		}
	}
	return nil, true, nil
}

// claimCardRefund finds or records the order's pending card refund (with its credit note, once) and
// claims it for this worker for two minutes. It returns nil when another worker holds the claim or is
// waiting out a back-off after a failure.
func (p *Payouts) claimCardRefund(ctx context.Context, tx pgx.Tx, orderID, storeID, provider, paymentID string, amount int64) (*cardRefund, bool, error) {
	if p.gatewayFor(provider) == nil {
		return nil, false, errors.New("card refunds are not set up")
	}
	c := &cardRefund{OrderID: orderID, StoreID: storeID, PaymentID: paymentID, Provider: provider}
	var claimedUntil *time.Time
	err := tx.QueryRow(ctx, `SELECT id::text, amount_paise, attempts, claimed_until, provider FROM card_refunds WHERE order_id::text = $1 AND status = 'pending' FOR UPDATE`,
		orderID).Scan(&c.ID, &c.AmountPaise, &c.Attempt, &claimedUntil, &c.Provider)
	if db.IsNoRows(err) {
		if err := tx.QueryRow(ctx, `INSERT INTO card_refunds (order_id, gateway_payment_id, amount_paise, provider) VALUES ($1, $2, $3, $4) RETURNING id::text`,
			orderID, paymentID, amount, provider).Scan(&c.ID); err != nil {
			return nil, false, err
		}
		c.AmountPaise = amount
		if p.Invoices != nil {
			if err := p.Invoices.CreditNote(ctx, tx, orderID, amount, "refund", "refund:"+c.ID); err != nil {
				return nil, false, err
			}
		}
	} else if err != nil {
		return nil, false, err
	}
	if claimedUntil != nil && claimedUntil.After(time.Now()) {
		return nil, false, nil
	}
	c.Attempt++
	if _, err := tx.Exec(ctx, `UPDATE card_refunds SET attempts = $2, claimed_until = now() + interval '2 minutes', updated_at = now() WHERE id::text = $1`,
		c.ID, c.Attempt); err != nil {
		return nil, false, err
	}
	return c, false, nil
}

// sendCardRefund asks the gateway for a claimed card refund (outside any transaction), then records
// it as sent with its ledger entries. After an earlier try it first asks the gateway whether that try
// went through, so a refund is never sent twice. A failure waits longer each time before the next try.
func (p *Payouts) sendCardRefund(ctx context.Context, c *cardRefund) (bool, error) {
	gw := p.gatewayFor(c.Provider)
	if gw == nil {
		return false, p.cardRefundFailed(ctx, c, errors.New(c.Provider+" refunds are not set up"))
	}
	refundID := ""
	if c.Attempt > 1 {
		id, found, err := gw.FindRefund(ctx, c.PaymentID, c.ID)
		if err != nil {
			return false, p.cardRefundFailed(ctx, c, err)
		}
		if found {
			refundID = id
		}
	}
	if refundID == "" {
		id, err := gw.Refund(ctx, c.PaymentID, c.AmountPaise, c.ID)
		if err != nil {
			return false, p.cardRefundFailed(ctx, c, err)
		}
		refundID = id
	}
	done := false
	err := db.WithTx(ctx, p.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE card_refunds SET status = 'sent', gateway_refund_id = $2, claimed_until = NULL, updated_at = now()
			WHERE id::text = $1 AND status = 'pending'`, c.ID, refundID)
		if err != nil || tag.RowsAffected() == 0 {
			return err // already recorded by an earlier run
		}
		if _, err := ledger.Post(ctx, tx, c.OrderID,
			ledger.Entry{Account: ledger.StoreDues(c.StoreID), AmountPaise: c.AmountPaise, Memo: "card refund"},
			ledger.Entry{Account: ledger.Bank, AmountPaise: -c.AmountPaise, Memo: "card refund paid"}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE orders SET payment_status = 'refunded' WHERE id::text = $1 AND payment_status = 'refund_due'`, c.OrderID)
		done = err == nil
		return err
	})
	return done, err
}

// gatewayFor is the gateway that took a payment (Razorpay or Zoho), which also returns it.
func (p *Payouts) gatewayFor(provider string) RefundGateway {
	if provider == "zoho" {
		return p.ZohoRefunds
	}
	return p.RefundGateway
}

// cardRefundFailed notes a failed try and backs off (5 minutes per try so far, at most an hour), so a
// gateway that is down is not hammered. The refund stays pending; finance sees the last error.
func (p *Payouts) cardRefundFailed(ctx context.Context, c *cardRefund, cause error) error {
	msg := cause.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	_, err := p.Pool.Exec(ctx, `UPDATE card_refunds SET last_error = $2, claimed_until = now() + make_interval(mins => least($3::int, 12) * 5), updated_at = now()
		WHERE id::text = $1 AND status = 'pending'`, c.ID, msg, c.Attempt)
	if err != nil {
		return err
	}
	return fmt.Errorf("card refund %s: %w", c.ID, cause)
}

// Routes registers the console's payout pages. Requesting: finance. Approving: the owner or another
// finance admin (never the person who asked). Exporting and marking sent: finance.
func (p *Payouts) Routes(mux *http.ServeMux, tokens *auth.Tokens) {
	finance := tokens.Require([]string{auth.KindAdmin}, auth.RoleFinance)
	mux.Handle("GET /v1/admin/payouts", finance(http.HandlerFunc(p.list)))
	mux.Handle("POST /v1/admin/payouts/pilot", finance(http.HandlerFunc(p.requestPilot)))
	mux.Handle("POST /v1/admin/payouts/{id}/approve", finance(http.HandlerFunc(p.approve)))
	mux.Handle("POST /v1/admin/payouts/export", finance(http.HandlerFunc(p.export)))
	mux.Handle("POST /v1/admin/payouts/{id}/sent", finance(http.HandlerFunc(p.markSent)))
}

// payoutRow is one payout in the console.
type payoutRow struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	BeneficiaryID string    `json:"beneficiary_id"`
	AmountPaise   int64     `json:"amount_paise"`
	VPAHint       string    `json:"vpa_hint"`
	Status        string    `json:"status"`
	NeedsSecond   bool      `json:"needs_second_approval"`
	RequestedBy   string    `json:"requested_by"`
	ApprovedBy    string    `json:"approved_by"`
	BankReference string    `json:"bank_reference"`
	CreatedAt     time.Time `json:"created_at"`
}

// list shows payouts (?status=).
func (p *Payouts) list(w http.ResponseWriter, r *http.Request) {
	rows, err := p.Pool.Query(r.Context(), `SELECT id::text, kind, beneficiary_id, amount_paise, vpa_hint, status, needs_second_approval, requested_by, approved_by,
		bank_reference, created_at FROM payouts WHERE ($1 = '' OR status = $1) ORDER BY created_at DESC LIMIT 500`, r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (payoutRow, error) {
		var x payoutRow
		return x, row.Scan(&x.ID, &x.Kind, &x.BeneficiaryID, &x.AmountPaise, &x.VPAHint, &x.Status, &x.NeedsSecond, &x.RequestedBy, &x.ApprovedBy,
			&x.BankReference, &x.CreatedAt)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"payouts": list})
}

// requestPilot asks to pay a pilot what the platform owes them (up to their balance). Body: {"pilot_id":"...","amount_paise":...}.
func (p *Payouts) requestPilot(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		PilotID     string `json:"pilot_id"`
		AmountPaise int64  `json:"amount_paise"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), p.Pool, func(tx pgx.Tx) error {
		var sealed, hint string
		if err := tx.QueryRow(r.Context(), `SELECT payout_vpa_sealed, payout_vpa_hint FROM pilots WHERE user_id::text = $1 FOR UPDATE`, req.PilotID).Scan(&sealed, &hint); err != nil {
			return httpx.NotFound("No such pilot.")
		}
		if sealed == "" {
			return httpx.Unprocessable("no_payout_upi", "The pilot has not set a payout UPI ID.")
		}
		owed, err := ledger.Balance(r.Context(), tx, ledger.PilotPayable(req.PilotID))
		if err != nil {
			return err
		}
		var pending int64
		if err := tx.QueryRow(r.Context(), `SELECT coalesce(sum(amount_paise), 0) FROM payouts WHERE kind = 'pilot' AND beneficiary_id = $1
			AND status IN ('requested','approved','exported')`, req.PilotID).Scan(&pending); err != nil {
			return err
		}
		if req.AmountPaise < p.Settings.Int("payouts.min_pilot_paise") || req.AmountPaise > -owed-pending {
			return httpx.Unprocessable("bad_amount", "The amount must be at least the minimum and no more than what the pilot is owed.")
		}
		second := req.AmountPaise > p.Settings.Int("payouts.four_eyes_paise")
		if err := tx.QueryRow(r.Context(), `INSERT INTO payouts (kind, beneficiary_id, amount_paise, vpa_sealed, vpa_hint, needs_second_approval, requested_by)
			VALUES ('pilot', $1, $2, $3, $4, $5, $6) RETURNING id::text`, req.PilotID, req.AmountPaise, sealed, hint, second, a.ID).Scan(&id); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, p.TrustProxy), Action: "request_payout", Entity: "payout", EntityID: id,
			After: map[string]any{"pilot": req.PilotID, "amount_paise": req.AmountPaise}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"payout_id": id})
}

// approve is the second pair of eyes: a different admin approves a requested payout.
func (p *Payouts) approve(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), p.Pool, func(tx pgx.Tx) error {
		var requestedBy, status, firstApprover string
		var needsSecond bool
		if err := tx.QueryRow(r.Context(), `SELECT requested_by, status, needs_second_approval, first_approved_by FROM payouts WHERE id::text = $1 FOR UPDATE`,
			r.PathValue("id")).Scan(&requestedBy, &status, &needsSecond, &firstApprover); err != nil {
			return httpx.NotFound("No such payout.")
		}
		if status != "requested" {
			return httpx.Conflict("not_requested", "Only a requested payout can be approved.")
		}
		if requestedBy == a.ID {
			return httpx.Forbidden("A second admin must approve: you asked for this payout.")
		}
		// A large payout the system asked for (a refund) has no human requester: two different admins
		// must approve it. The first approval is recorded; the second one releases it.
		if needsSecond && requestedBy == "system" {
			if firstApprover == a.ID {
				return httpx.Forbidden("A different admin must give the second approval.")
			}
			if firstApprover == "" {
				if _, err := tx.Exec(r.Context(), `UPDATE payouts SET first_approved_by = $2, updated_at = now() WHERE id::text = $1`, r.PathValue("id"), a.ID); err != nil {
					return err
				}
				return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, p.TrustProxy), Action: "first_approve_payout", Entity: "payout", EntityID: r.PathValue("id")})
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE payouts SET status = 'approved', approved_by = $2, updated_at = now() WHERE id::text = $1`, r.PathValue("id"), a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, p.TrustProxy), Action: "approve_payout", Entity: "payout", EntityID: r.PathValue("id")})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// export writes every approved payout to a bank file (CSV for bulk upload in net banking) and marks
// them exported. In the fake mode they are sent at once.
func (p *Payouts) export(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	batch := "B" + time.Now().Format("20060102150405")
	var buf bytes.Buffer
	cw := csvsafe.NewWriter(&buf)
	_ = cw.Write([]string{"payout_id", "upi_id", "amount_rupees", "reference"})
	count := 0
	err := db.WithTx(r.Context(), p.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `UPDATE payouts SET status = 'exported', batch_id = $1, updated_at = now() WHERE status = 'approved'
			RETURNING id::text, vpa_sealed, amount_paise`, batch)
		if err != nil {
			return err
		}
		type line struct {
			id, sealed string
			amount     int64
		}
		lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
			var l line
			return l, row.Scan(&l.id, &l.sealed, &l.amount)
		})
		if err != nil {
			return err
		}
		for _, l := range lines {
			vpa, err := p.Box.Open(l.sealed)
			if err != nil {
				return err
			}
			_ = cw.Write([]string{l.id, vpa, rupeesText(l.amount), batch})
			count++
			if p.Settings.Text("payouts.provider") == "fake" && !p.Settings.IsProduction() {
				if err := sent(r.Context(), tx, l.id, "FAKE"+batch); err != nil {
					return err
				}
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, p.TrustProxy), Action: "export_payouts", Entity: "payout_batch",
			EntityID: batch, Details: map[string]int{"count": count}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	_ = cw.Flush()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="payouts-`+batch+`.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// rupeesText writes paise as "123.45" (the bank file's amount format).
func rupeesText(p int64) string { return fmt.Sprintf("%d.%02d", p/100, p%100) }

// markSent records that the bank paid a payout (with its reference) and posts the ledger.
func (p *Payouts) markSent(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var req struct {
		BankReference string `json:"bank_reference"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ref := strings.TrimSpace(req.BankReference)
	if len(ref) < 4 || len(ref) > 40 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_reference", "Enter the bank's reference for this payment."))
		return
	}
	err := db.WithTx(r.Context(), p.Pool, func(tx pgx.Tx) error {
		if err := sent(r.Context(), tx, r.PathValue("id"), ref); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, p.TrustProxy), Action: "payout_sent", Entity: "payout",
			EntityID: r.PathValue("id"), Details: map[string]string{"bank_reference": ref}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sent marks an exported payout paid and moves the money out of the bank in the ledger.
func sent(ctx context.Context, tx pgx.Tx, payoutID, bankRef string) error {
	var kind, beneficiary string
	var order *string
	var amount int64
	err := tx.QueryRow(ctx, `UPDATE payouts SET status = 'sent', bank_reference = $2, updated_at = now() WHERE id::text = $1 AND status = 'exported'
		RETURNING kind, beneficiary_id, order_id::text, amount_paise`, payoutID, bankRef).Scan(&kind, &beneficiary, &order, &amount)
	if db.IsNoRows(err) {
		return httpx.NotFound("No such exported payout.")
	}
	if err != nil {
		return err
	}
	from := ledger.CustomerRefunds
	if kind == "pilot" {
		from = ledger.PilotPayable(beneficiary)
	}
	orderID := ""
	if order != nil {
		orderID = *order
	}
	if _, err := ledger.Post(ctx, tx, orderID,
		ledger.Entry{Account: from, AmountPaise: amount, Memo: "paid out"},
		ledger.Entry{Account: ledger.Bank, AmountPaise: -amount, Memo: "bank payout " + bankRef}); err != nil {
		return err
	}
	if kind == "customer_refund" && order != nil {
		_, err = tx.Exec(ctx, `UPDATE orders SET payment_status = 'refunded' WHERE id::text = $1`, *order)
	}
	return err
}
