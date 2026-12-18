// Package coins holds HL coins (MASTER_PROMPT 5.16.9): reward points, not money. They are never
// bought, never paid out and never moved between people. Amounts are kept in paise of value.
//
//   - Earning: on delivered orders, only after the return window ends, by a rule the admin sets
//     (off until set). Store staff earn nothing on their own store's orders.
//   - Expiry: 12 months after they are earned (setting). Spending uses the oldest coins first.
//   - Limits: each product line allows coins up to the store's max_coin_bp, never above the admin's
//     cap (default 20%); an order never uses more than the sum of its lines' limits.
//   - Reversal: coins earned on an order are taken back if it is refunded; coins spent on a cancelled
//     order are given back.
//   - The platform pays for coins: a ledger liability (step 8). (Lawyer: stay outside RBI prepaid-
//     instrument rules; CA: GST treatment.)
//
// Every movement is a row in the append-only coins_entries table, recorded once per order.
package coins

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/settings"
)

// init registers the coins settings.
func init() {
	g := "HL coins"
	settings.Register(
		settings.Def{Key: "coins.earn_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "0", Min: 0, Max: 10000,
			Label: "Coins earned on an order", Help: "Share of the item value given back as coins after the return window. 0 = earning is off. 10000 = 100%."},
		settings.Def{Key: "coins.first_order_of_month_only", Group: g, Kind: settings.KindBool, Default: "true",
			Label: "Only the month's first order earns", Help: "For example \"100% back on your first order this month\"."},
		settings.Def{Key: "coins.max_earn_paise", Group: g, Kind: settings.KindNumber, Unit: "paise", Default: "10000", Min: 0, Max: 10_000_000,
			Label: "Most coins one order can earn", Help: "10000 paise = ₹100 of coins."},
		settings.Def{Key: "coins.admin_cap_bp", Group: g, Kind: settings.KindNumber, Unit: "bp", Default: "2000", Min: 0, Max: 10000,
			Label: "Most of a line that coins may pay", Help: "Stores choose their own limit per product, never above this. 2000 = 20%."},
		settings.Def{Key: "coins.expiry_months", Group: g, Kind: settings.KindNumber, Unit: "months", Default: "12", Min: 1, Max: 36,
			Label: "Coins expire after", Help: ""},
		settings.Def{Key: "coins.store_reimbursement", Group: g, Kind: settings.KindBool, Default: "false",
			Label: "Pay stores for coins beyond their dues", Help: "Off: coins on an order can lower the store's dues to zero but never below. On: the platform pays the store the rest. (CA)"},
	)
}

// Errors for coin movements.
var (
	ErrNotEnough = httpx.Conflict("not_enough_coins", "You do not have that many coins.")
	ErrAlready   = errors.New("already recorded")
)

// Balance returns a person's usable coins (paise of value), oldest expiry first.
func Balance(ctx context.Context, q db.Querier, userID string) (int64, error) {
	var b int64
	err := q.QueryRow(ctx, `SELECT coalesce(sum(delta_paise), 0) FROM coins_entries WHERE user_id::text = $1`, userID).Scan(&b)
	return b, err
}

// lockPerson serialises coin changes for one person (so two orders cannot spend the same coins).
func lockPerson(ctx context.Context, q db.Querier, userID string) error {
	_, err := q.Exec(ctx, `SELECT 1 FROM users WHERE id::text = $1 FOR UPDATE`, userID)
	return err
}

// Earn gives coins for a delivered order whose return window has ended. Recorded once per order.
func Earn(ctx context.Context, q db.Querier, s *settings.Store, userID, orderRef string, amountPaise int64, at time.Time) error {
	if amountPaise <= 0 {
		return nil
	}
	expires := at.AddDate(0, int(s.Int("coins.expiry_months")), 0)
	tag, err := q.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference, expires_at) VALUES ($1, $2, 'earn', $3, $4)
		ON CONFLICT DO NOTHING`, userID, amountPaise, orderRef, expires)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrAlready
	}
	return err
}

// EarnAmount works out the coins an order earns under the admin's rule (0 when earning is off, or
// when the rule allows only the month's first order and this is not it).
func EarnAmount(s *settings.Store, itemValuePaise int64, firstOrderOfMonth bool) int64 {
	bp := s.Int("coins.earn_bp")
	if bp <= 0 || itemValuePaise <= 0 {
		return 0
	}
	if s.Bool("coins.first_order_of_month_only") && !firstOrderOfMonth {
		return 0
	}
	return min(itemValuePaise*bp/10_000, s.Int("coins.max_earn_paise"))
}

// Spend uses coins on an order (oldest first, the expired ones were already removed by Expire). It
// fails if the person has fewer coins. Recorded once per order.
func Spend(ctx context.Context, q db.Querier, userID, orderRef string, amountPaise int64) error {
	if amountPaise <= 0 {
		return nil
	}
	if err := lockPerson(ctx, q, userID); err != nil {
		return err
	}
	bal, err := Balance(ctx, q, userID)
	if err != nil {
		return err
	}
	if bal < amountPaise {
		return ErrNotEnough
	}
	tag, err := q.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference) VALUES ($1, $2, 'spend', $3) ON CONFLICT DO NOTHING`,
		userID, -amountPaise, orderRef)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrAlready
	}
	return err
}

// RefundSpend gives back the coins an order spent (the order was cancelled). Recorded once.
func RefundSpend(ctx context.Context, q db.Querier, userID, orderRef string) error {
	var spent int64
	err := q.QueryRow(ctx, `SELECT -delta_paise FROM coins_entries WHERE user_id::text = $1 AND reason = 'spend' AND reference = $2`, userID, orderRef).Scan(&spent)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference) VALUES ($1, $2, 'refund_spend', $3) ON CONFLICT DO NOTHING`,
		userID, spent, orderRef)
	return err
}

// ReverseEarn takes back the coins an order earned (it was refunded after earning). If the person has
// already spent them, the balance may not go below zero: only what is left is taken back.
func ReverseEarn(ctx context.Context, q db.Querier, userID, orderRef string) error {
	if err := lockPerson(ctx, q, userID); err != nil {
		return err
	}
	var earned int64
	err := q.QueryRow(ctx, `SELECT delta_paise FROM coins_entries WHERE user_id::text = $1 AND reason = 'earn' AND reference = $2`, userID, orderRef).Scan(&earned)
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	bal, err := Balance(ctx, q, userID)
	if err != nil {
		return err
	}
	take := min(earned, max(bal, 0))
	if take <= 0 {
		return nil
	}
	_, err = q.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference) VALUES ($1, $2, 'reverse_earn', $3) ON CONFLICT DO NOTHING`,
		userID, -take, orderRef)
	return err
}

// Expire removes coins whose 12 months have passed. Spending uses the oldest coins first, so an
// earn's unused part is what is left after older spends. Runs daily; returns how many earns expired.
func Expire(ctx context.Context, pool *pgxpool.Pool, now time.Time) (int, error) {
	rows, err := pool.Query(ctx, `SELECT DISTINCT user_id::text FROM coins_entries e WHERE reason = 'earn' AND expires_at <= $1
		AND NOT EXISTS (SELECT 1 FROM coins_entries x WHERE x.reason = 'expire' AND x.earned_id = e.id) LIMIT 1000`, now)
	if err != nil {
		return 0, err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	expired := 0
	for _, u := range users {
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			if err := lockPerson(ctx, tx, u); err != nil {
				return err
			}
			n, err := expireFor(ctx, tx, u, now)
			expired += n
			return err
		})
		if err != nil {
			return expired, err
		}
	}
	return expired, nil
}

// expireFor expires one person's lapsed coins, walking their history oldest first.
func expireFor(ctx context.Context, q db.Querier, userID string, now time.Time) (int, error) {
	rows, err := q.Query(ctx, `SELECT id, delta_paise, reason, expires_at, earned_id FROM coins_entries WHERE user_id::text = $1 ORDER BY id`, userID)
	if err != nil {
		return 0, err
	}
	type entry struct {
		id      int64
		delta   int64
		reason  string
		expires *time.Time
		earned  *int64
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		return e, row.Scan(&e.id, &e.delta, &e.reason, &e.expires, &e.earned)
	})
	if err != nil {
		return 0, err
	}
	// left[id] is what remains of each earn after using coins oldest first.
	type lot struct {
		id      int64
		left    int64
		expires time.Time
	}
	var lots []*lot
	alreadyExpired := map[int64]bool{}
	use := func(amount int64) {
		for _, l := range lots {
			if amount <= 0 {
				return
			}
			take := min(l.left, amount)
			l.left -= take
			amount -= take
		}
	}
	for _, e := range list {
		switch {
		case e.reason == "earn":
			lots = append(lots, &lot{id: e.id, left: e.delta, expires: *e.expires})
		case e.reason == "expire" && e.earned != nil:
			alreadyExpired[*e.earned] = true
			for _, l := range lots {
				if l.id == *e.earned {
					l.left += e.delta // e.delta is negative
				}
			}
		case e.delta < 0:
			use(-e.delta)
		default:
			// Coins given back (refund_spend, adjust) start a new lot with the soonest expiry still running.
			lots = append(lots, &lot{left: e.delta, expires: now.AddDate(1, 0, 0)})
		}
	}
	n := 0
	for _, l := range lots {
		if l.id == 0 || alreadyExpired[l.id] || l.left <= 0 || l.expires.After(now) {
			continue
		}
		if _, err := q.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference, earned_id, note) VALUES ($1, $2, 'expire', $3, $4, 'expired')`,
			userID, -l.left, fmt.Sprintf("expire:%d", l.id), l.id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// LineCap is the coin limit of one order line.
type LineCap struct {
	// LinePaise is the line's value.
	LinePaise int64
	// StoreMaxBP is the store's own limit for the product (offers.max_coin_bp).
	StoreMaxBP int
}

// MaxSpend returns the most coins an order may use: the sum of each line's limit, where a line's
// limit is the smaller of the store's and the admin's cap.
func MaxSpend(s *settings.Store, lines []LineCap) int64 {
	adminCap := int(s.Int("coins.admin_cap_bp"))
	var total int64
	for _, l := range lines {
		bp := min(l.StoreMaxBP, adminCap)
		if bp > 0 && l.LinePaise > 0 {
			total += l.LinePaise * int64(bp) / 10_000
		}
	}
	return total
}

// HTTP serves the customer's coins page.
type HTTP struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Tokens checks sign-in.
	Tokens *auth.Tokens
}

// Routes registers the endpoint.
func (h *HTTP) Routes(mux *http.ServeMux) {
	mux.Handle("GET /v1/me/coins", h.Tokens.Require([]string{auth.KindCustomer})(http.HandlerFunc(h.mine)))
}

// mine returns the caller's balance, coins expiring in 30 days, and recent history.
func (h *HTTP) mine(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	bal, err := Balance(r.Context(), h.Pool, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := h.Pool.Query(r.Context(), `SELECT delta_paise, reason, reference, expires_at, created_at FROM coins_entries
		WHERE user_id = $1 ORDER BY id DESC LIMIT 50`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type item struct {
		DeltaPaise int64      `json:"delta_paise"`
		Reason     string     `json:"reason"`
		Reference  string     `json:"reference"`
		ExpiresAt  *time.Time `json:"expires_at,omitempty"`
		At         time.Time  `json:"at"`
	}
	history, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var it item
		return it, row.Scan(&it.DeltaPaise, &it.Reason, &it.Reference, &it.ExpiresAt, &it.At)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"balance_paise": bal, "history": history,
		"note": "HL coins are reward points, not money: they cannot be bought, cashed or transferred."})
}

// GrantWeightCredit gives coins for a loose item that weighed less than ordered on an order already
// paid straight to the store (the store's dues pay for them). They never expire: they stand in for
// money the customer paid. Recorded once per reference ("weight:<order>:<line>").
func GrantWeightCredit(ctx context.Context, q db.Querier, userID, reference string, amountPaise int64) error {
	if amountPaise <= 0 || reference == "" {
		return fmt.Errorf("coins: bad weight credit %d %q", amountPaise, reference)
	}
	tag, err := q.Exec(ctx, `INSERT INTO coins_entries (user_id, delta_paise, reason, reference, note) VALUES ($1, $2, 'weight_adjust', $3, 'lighter weight')
		ON CONFLICT DO NOTHING`, userID, amountPaise, reference)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrAlready
	}
	return err
}
