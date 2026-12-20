// Package payments takes customers' and stores' money through the providers of MASTER_PROMPT 5.16:
//
//   - upi_store: goods paid straight to the store's UPI ID (a fixed-amount UPI link or QR);
//   - upi_at_door and cash: collected at the door (confirmed by the pilot and the store);
//   - upi_platform: the platform's own UPI ID (store credit top-ups, parcels);
//   - razorpay: cards, EMI and net banking, only where the category allows it;
//   - zoho: UPI, cards and net banking through Zoho Payments, when the switchboard turns it on;
//   - fake: tests and staging only (production refuses it).
//
// A payment counts as received only after a trusted confirmation: a signed bank callback (5-minute
// window, amount and reference checked, UTR used once), a verified Razorpay signature or webhook
// (HMAC over the raw body, each event once), the store confirming its own UPI receipt, or finance
// entering the UTR. The payer's "success" screen is never trusted, and the app never sends amounts.
package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/settle"
	"hyperlocall/internal/upi"
)

// init registers the payment settings.
func init() {
	g := "Payments"
	settings.Register(
		settings.Def{Key: "payments.provider", Group: g, Kind: settings.KindChoice, Default: "fake", Options: []string{"fake", "live"},
			NotInProduction: []string{"fake"},
			Label:           "Payments mode", Help: "live: real UPI confirmations and Razorpay. fake: tests and staging only (money is pretend)."},
		settings.Def{Key: "payments.platform_vpa", Group: g, Kind: settings.KindText, Default: "", Pattern: `^([a-zA-Z0-9][a-zA-Z0-9.\-_]{1,254}@[a-zA-Z][a-zA-Z0-9]{1,63})?$`,
			PatternHelp: "a UPI ID like hyperlocall@icici", Label: "Platform UPI ID", Help: "Store credit top-ups, parcels and platform services are paid here."},
		settings.Def{Key: "payments.platform_payee_name", Group: g, Kind: settings.KindText, Default: "HyperLocall", MaxLength: 40,
			Label: "Name shown to people paying the platform", Help: ""},
		settings.Def{Key: "payments.bank_callback_secret", Group: g, Kind: settings.KindSecret,
			Label: "Bank callback secret", Help: "Shared with the bank adapter that signs payment notices for the platform's UPI ID (at least 16 characters)."},
		settings.Def{Key: "payments.razorpay_key_id", Group: g, Kind: settings.KindText, Default: "", Pattern: `^(rzp_(test|live)_[A-Za-z0-9]{6,32})?$`,
			PatternHelp: "a key id like rzp_live_ABC123", Label: "Razorpay key id", Help: "Razorpay Dashboard → Settings → API keys. Test keys first, then live keys."},
		settings.Def{Key: "payments.razorpay_key_secret", Group: g, Kind: settings.KindSecret, Label: "Razorpay key secret", Help: ""},
		settings.Def{Key: "payments.razorpay_webhook_secret", Group: g, Kind: settings.KindSecret, Label: "Razorpay webhook secret", Help: "Razorpay Dashboard → Webhooks."},
		settings.Def{Key: "payments.topup_expire_hours", Group: g, Kind: settings.KindNumber, Unit: "hours", Default: "72", Min: 1, Max: 720,
			Label: "Close unpaid token top-ups after", Help: "A top-up nobody paid or claimed is closed after this long. Money that still arrives later is credited."},
		settings.Def{Key: "payments.utr_claims_per_hour", Group: g, Kind: settings.KindNumber, Default: "10", Min: 1, Max: 100,
			Label: "UPI numbers a customer may type per hour", Help: "Limits customers typing UTRs after paying a store's UPI ID, so nobody can probe which numbers are taken."},
	)
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		var p []string
		if get("payments.provider") == "live" {
			if get("payments.platform_vpa") == "" || len(get("payments.bank_callback_secret")) < 16 {
				p = append(p, "Live payments need the platform UPI ID and a bank callback secret of at least 16 characters")
			}
			if get("payments.razorpay_key_id") != "" && (get("payments.razorpay_key_secret") == "" || get("payments.razorpay_webhook_secret") == "") {
				p = append(p, "Razorpay needs its key secret and webhook secret")
			}
			if get("payments.allow_platform_collection_for_retail") == "true" && get("payments.razorpay_key_id") == "" {
				p = append(p, "Card payments for store orders are switched on, but the Razorpay keys are not set")
			}
		}
		return p
	})
}

// Gateway is the card/EMI provider (Razorpay). Only the server creates gateway orders, always with
// the amount it worked out.
type Gateway interface {
	// CreateOrder asks the gateway for an order of amountPaise and returns its id.
	CreateOrder(ctx context.Context, amountPaise int64, receipt string) (string, error)
	// Refund returns money of a captured payment; receipt is our own id for the refund.
	Refund(ctx context.Context, paymentID string, amountPaise int64, receipt string) (string, error)
	// FindRefund looks for an earlier refund of the payment made with this receipt.
	FindRefund(ctx context.Context, paymentID, receipt string) (string, bool, error)
}

// Service holds what payments need.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the payment settings and keys.
	Settings *settings.Store
	// Orders confirms paid orders.
	Orders *orders.Service
	// Box seals the payer's UPI ID (for refunds to the source).
	Box *secretbox.Box
	// Gateway is Razorpay (or the fake in tests).
	Gateway Gateway
	// Zoho is Zoho Payments, read from the settings on every call (off until the switchboard turns
	// it on).
	Zoho ZohoGateway
	// Invoices issues the receipt for prepaid tokens (nil in tests that do not need it).
	Invoices *settle.Service
	// TrustProxy makes ClientIP read X-Forwarded-For (behind Caddy only).
	TrustProxy bool
	// Limiter rate-limits customers typing UTRs (nil = no limit, in tests).
	Limiter *httpx.Limiter
	// PublicBaseURL is the API's public address, for the hosted checkout links.
	PublicBaseURL string
	// LinkKey signs hosted checkout links (derived from the server's signing secret).
	LinkKey []byte
	// Notify tells a store to check a UPI payment in its bank app (nil = no notes, in tests).
	Notify *notify.Engine
}

// errNotThisPayment is a Razorpay return that names another order's payment.
var errNotThisPayment = httpx.NotFound("Payment not found.")

// Payment is one payment row.
type Payment struct {
	ID, Kind, Provider, Reference, PayeeVPA, Status string
	OrderID, StoreID, GatewayOrderID, UTR           *string
	PilotID                                         *string // set only on a pilot token top-up
	BrandID                                         *int64  // set only on a brand wallet top-up
	AmountPaise                                     int64
}

// lockPayment reads and locks a payment by reference.
func lockPayment(ctx context.Context, q db.Querier, where, value string) (*Payment, error) {
	var p Payment
	err := q.QueryRow(ctx, `SELECT id::text, kind, provider, reference, payee_vpa, status, order_id::text, store_id::text, gateway_order_id, utr, amount_paise, pilot_id::text, brand_id
		FROM payments WHERE `+where+` = $1 FOR UPDATE`, value).
		Scan(&p.ID, &p.Kind, &p.Provider, &p.Reference, &p.PayeeVPA, &p.Status, &p.OrderID, &p.StoreID, &p.GatewayOrderID, &p.UTR, &p.AmountPaise, &p.PilotID, &p.BrandID)
	if db.IsNoRows(err) {
		return nil, httpx.NotFound("Payment not found.")
	}
	return &p, err
}

// event records a step in a payment's history.
func event(ctx context.Context, q db.Querier, paymentID, kind string, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	_, err := q.Exec(ctx, `INSERT INTO payment_events (payment_id, kind, detail) VALUES ($1, $2, $3)`, paymentID, kind, detail)
	return err
}

// ErrAmount is returned when a confirmation's amount differs from the payment's.
var ErrAmount = httpx.Unprocessable("amount_mismatch", "The amount does not match this payment.")

// ErrUTRUsed is returned when a UTR was already used for another payment.
var ErrUTRUsed = httpx.Conflict("utr_used", "This UPI transaction number was already used.")

// utrFree refuses a UTR (already normalised) that backs another payment (confirmed, or with
// withClaims also claimed on a payment still open or paid) or a store refund paid by UPI. The
// unique indexes payments_utr_once, payments_claimed_utr_once and store_refunds_utr_once (0044)
// enforce each column on its own; this check covers the numbers across them.
func utrFree(ctx context.Context, q db.Querier, paymentID, utr string, withClaims bool) error {
	var used bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payments WHERE id::text <> $1 AND (utr = $2
			OR ($3 AND claimed_utr = $2 AND status IN ('created', 'claimed', 'paid'))))
		OR EXISTS (SELECT 1 FROM store_refunds WHERE utr = $2)`, paymentID, utr, withClaims).Scan(&used); err != nil {
		return err
	}
	if used {
		return ErrUTRUsed
	}
	return nil
}

// confirm marks a payment paid after a trusted confirmation, then moves the order on or credits the
// store's or pilot's top-up. A second confirmation of a paid payment changes nothing.
func (s *Service) confirm(ctx context.Context, tx pgx.Tx, p *Payment, by, byID, utr string, amountPaise int64, payerVPA string) error {
	if p.Status == "paid" {
		return nil
	}
	// lateTopup is a token top-up closed for being unpaid whose money arrived after all: the buyer
	// still gets the tokens they paid for (closing it was only tidying).
	lateTopup := p.Status == "expired" && (p.Kind == "topup" || p.Kind == "pilot_topup" || p.Kind == "brand_topup")
	if (p.Status == "failed" || p.Status == "expired") && !lateTopup {
		return httpx.Conflict("payment_closed", "This payment is closed; the money will be returned if it arrived.")
	}
	if amountPaise != p.AmountPaise {
		_ = event(ctx, tx, p.ID, "amount_mismatch", map[string]any{"got": amountPaise, "by": by})
		return ErrAmount
	}
	var utrArg *string
	if utr = upi.NormalizeUTR(utr); utr != "" {
		if !upi.ValidUTR(utr) {
			return httpx.Unprocessable("bad_utr", "A UPI transaction number has 12 digits.")
		}
		// A bank or gateway notice is the truth about its own UTR; a person's confirmation must not
		// reuse a number another payment already claimed or a store refund already used.
		if err := utrFree(ctx, tx, p.ID, utr, by != "bank" && by != "gateway"); err != nil {
			return err
		}
		utrArg = &utr
	}
	sealed := ""
	if payerVPA != "" && s.Box != nil {
		sealed, _ = s.Box.Seal(payerVPA)
	}
	_, err := tx.Exec(ctx, `UPDATE payments SET status = 'paid', utr = coalesce($2, utr), confirmed_by = $3, confirmed_by_id = $4, confirmed_at = now(),
		payer_vpa_sealed = CASE WHEN $5 <> '' THEN $5 ELSE payer_vpa_sealed END WHERE id::text = $1`, p.ID, utrArg, by, byID, sealed)
	if db.IsUniqueViolation(err, "payments_utr_once") {
		return ErrUTRUsed
	}
	if err != nil {
		return err
	}
	if err := event(ctx, tx, p.ID, "paid", map[string]any{"by": by, "after_expiry": lateTopup}); err != nil {
		return err
	}
	switch p.Kind {
	case "order":
		var orderStatus string
		if err := tx.QueryRow(ctx, `SELECT status FROM orders WHERE id::text = $1`, *p.OrderID).Scan(&orderStatus); err != nil {
			return err
		}
		if orderStatus == "cancelled" {
			return s.paidAfterCancel(ctx, tx, p, by, amountPaise)
		}
		if p.Provider == "upi_platform" {
			// A platform service (a parcel): paid in advance by the sender, or at the door by the
			// receiver. The money is held until the delivery (package settle).
			if err := s.Orders.MarkPlatformPaid(ctx, tx, *p.OrderID, amountPaise, by); err != nil {
				return err
			}
			return settle.PlatformMoneyIn(ctx, tx, *p.OrderID, ledger.Bank, amountPaise, "platform service paid by UPI")
		}
		if err := s.Orders.MarkPaid(ctx, tx, *p.OrderID, amountPaise, by); err != nil {
			return err
		}
		if p.Provider == "razorpay" || p.Provider == "zoho" {
			// The money reached the platform's bank: the platform now owes the store the bill (the
			// store's dues go down by it; settlement at delivery adds what the store owes back).
			_, err = ledger.Post(ctx, tx, *p.OrderID,
				ledger.Entry{Account: ledger.Bank, AmountPaise: amountPaise, Memo: "card payment received"},
				ledger.Entry{Account: ledger.StoreDues(*p.StoreID), AmountPaise: -amountPaise, Memo: "card payment held for the store"})
		}
		return err
	case "topup":
		if _, err := ledger.Post(ctx, tx, "",
			ledger.Entry{Account: ledger.Bank, AmountPaise: amountPaise, Memo: "credit top-up received"},
			ledger.Entry{Account: ledger.StoreCredit(*p.StoreID), AmountPaise: -amountPaise, Memo: "prepaid credits bought"}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE credit_topups SET status = 'credited' WHERE payment_id::text = $1`, p.ID); err != nil {
			return err
		}
		if s.Invoices != nil {
			if err := s.Invoices.IssueTokenReceipt(ctx, tx, p.ID, *p.StoreID, "", amountPaise); err != nil {
				return err
			}
		}
		if _, err := ledger.ApplyCredits(ctx, tx, *p.StoreID, ""); err != nil {
			return err
		}
		return partners.RefreshCanSell(ctx, tx, *p.StoreID)
	case "pilot_topup":
		// A pilot bought tokens: they count from now on (dispatch reads pilots.credit_paise).
		if _, err := ledger.Post(ctx, tx, "",
			ledger.Entry{Account: ledger.Bank, AmountPaise: amountPaise, Memo: "pilot token top-up received"},
			ledger.Entry{Account: ledger.PilotCredit(*p.PilotID), AmountPaise: -amountPaise, Memo: "pilot tokens bought"}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE credit_topups SET status = 'credited' WHERE payment_id::text = $1`, p.ID); err != nil {
			return err
		}
		if s.Invoices != nil {
			return s.Invoices.IssueTokenReceipt(ctx, tx, p.ID, "", *p.PilotID, amountPaise)
		}
		return nil
	case "brand_topup":
		// A brand paid into its wallet: brand-funded promotions and ads draw on it from now on. The
		// wallet is money held for the brand (a liability) until it is spent.
		if _, err := ledger.Post(ctx, tx, "",
			ledger.Entry{Account: ledger.Bank, AmountPaise: amountPaise, Memo: "brand wallet top-up received"},
			ledger.Entry{Account: ledger.BrandWallet(*p.BrandID), AmountPaise: -amountPaise, Memo: "brand wallet top-up"}); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE credit_topups SET status = 'credited' WHERE payment_id::text = $1`, p.ID)
		return err
	}
	return nil
}

// VerifyRazorpaySignature checks the signature Razorpay Checkout returns for a payment:
// hex(HMAC-SHA256(key_secret, order_id + "|" + payment_id)), compared in constant time.
func VerifyRazorpaySignature(keySecret, orderID, paymentID, signature string) bool {
	if keySecret == "" || orderID == "" || paymentID == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(keySecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	return hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(signature)))
}

// VerifyRazorpayWebhook checks a webhook: hex(HMAC-SHA256(webhook_secret, raw body)) in the
// X-Razorpay-Signature header, compared in constant time.
func VerifyRazorpayWebhook(secret string, body []byte, signature string) bool {
	if len(secret) < 8 || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(strings.ToLower(signature)))
}

// FakeGateway is the test gateway (production refuses the fake payments mode).
type FakeGateway struct{}

// CreateOrder implements Gateway.
func (FakeGateway) CreateOrder(_ context.Context, amountPaise int64, receipt string) (string, error) {
	if amountPaise <= 0 {
		return "", errors.New("bad amount")
	}
	return "order_fake_" + receipt, nil
}

// Refund implements Gateway.
func (FakeGateway) Refund(_ context.Context, paymentID string, _ int64, _ string) (string, error) {
	return "rfnd_fake_" + paymentID, nil
}

// FindRefund implements Gateway (the fake keeps no history: an earlier try never went through).
func (FakeGateway) FindRefund(context.Context, string, string) (string, bool, error) {
	return "", false, nil
}

// paidAfterCancel books money that reached someone for an order that was already cancelled (the
// payment window ran out first). The order stays cancelled and the whole amount is refunded by
// whoever holds it: the shop for UPI paid straight to it (a store refund), the platform for online
// (Zoho, Razorpay: back through the gateway) and platform-UPI payments (a refund payout).
func (s *Service) paidAfterCancel(ctx context.Context, tx pgx.Tx, p *Payment, by string, amountPaise int64) error {
	toStore := p.Provider == "upi_store" || p.Provider == "upi_at_door"
	if err := s.Orders.MarkPaidAfterCancel(ctx, tx, *p.OrderID, amountPaise, toStore, by); err != nil {
		return err
	}
	if err := event(ctx, tx, p.ID, "paid_after_cancel", map[string]any{"by": by}); err != nil {
		return err
	}
	switch {
	case (p.Provider == "razorpay" || p.Provider == "zoho") && p.StoreID != nil:
		// The same entries as a payment in time; the gateway refund reverses them.
		_, err := ledger.Post(ctx, tx, *p.OrderID,
			ledger.Entry{Account: ledger.Bank, AmountPaise: amountPaise, Memo: "card payment received after the cancel"},
			ledger.Entry{Account: ledger.StoreDues(*p.StoreID), AmountPaise: -amountPaise, Memo: "card payment held for the refund"})
		return err
	case p.Provider == "razorpay" || p.Provider == "zoho":
		return settle.PlatformMoneyIn(ctx, tx, *p.OrderID, ledger.Bank, amountPaise, "online payment received after the cancel")
	case p.Provider == "upi_platform":
		return settle.PlatformMoneyIn(ctx, tx, *p.OrderID, ledger.Bank, amountPaise, "platform service paid after the cancel")
	}
	return nil
}

// ExpireTopups closes token top-ups (store, pilot and brand wallet) that nobody paid or claimed within the
// setting payments.topup_expire_hours, so old payment links stop showing as pending. A claimed
// top-up (the payer entered a UTR) waits for finance instead. Returns how many were closed.
func (s *Service) ExpireTopups(ctx context.Context) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `WITH old AS (
			UPDATE payments SET status = 'expired'
			WHERE kind IN ('topup','pilot_topup','brand_topup') AND status = 'created' AND created_at < now() - make_interval(hours => $1::int)
			RETURNING id),
		closed AS (UPDATE credit_topups SET status = 'expired' WHERE payment_id IN (SELECT id FROM old) AND status = 'pending' RETURNING 1),
		logged AS (INSERT INTO payment_events (payment_id, kind) SELECT id, 'expired' FROM old RETURNING 1)
		SELECT count(*) FROM old`, s.Settings.Int("payments.topup_expire_hours")).Scan(&n)
	return n, err
}
