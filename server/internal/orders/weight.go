package orders

// Weight credits. A loose item weighed lighter than ordered costs less (WeighLine). When the
// customer already paid the store directly (UPI to the store), the difference used to be a manual
// store refund; instead the worker gives it back as HL coins at once, charged to the store's dues
// (ledger: Dr store dues, Cr platform:coins). Razorpay payments keep their automatic gateway refund,
// and cash on delivery simply collects the lower total.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/ledger"
)

// JobWeightCredit credits one weighed line ({"order_id","line_no"}).
const JobWeightCredit = "orders.weight_credit"

// JobWeightSweep re-queues weight credits whose job was lost.
const JobWeightSweep = "orders.weight_credit_sweep"

// WeightCreditJob is the payload of JobWeightCredit.
type WeightCreditJob struct {
	OrderID string `json:"order_id"`
	LineNo  int    `json:"line_no"`
}

// WeightDelta is what the customer gets back for a line weighed lighter: the ordered line price
// less the weighed price (rounded down in the customer's favour, as WeighLine prices it).
func WeightDelta(linePaise int64, orderedG, weighedG int) int64 {
	if orderedG <= 0 || weighedG <= 0 || weighedG >= orderedG {
		return 0
	}
	return linePaise - linePaise*int64(weighedG)/int64(orderedG)
}

// creditsByCoins reports whether a lighter weight on this order is given back as coins: the money
// was paid straight to the store (no platform refund can reach it).
func creditsByCoins(o *Order) bool {
	return o.DirectPilotPay && o.StoreID != "" && (o.PaymentStatus == "paid" || o.PaymentStatus == "refund_due")
}

// reduceForWeight lowers the bill for a lighter line. Paid-to-store orders get coins (queued in the
// same transaction); every other order goes the usual way (reduceOrder).
func (s *Service) reduceForWeight(ctx context.Context, tx pgx.Tx, o *Order, lineNo int, deltaPaise int64) error {
	if deltaPaise <= 0 {
		return nil
	}
	if !creditsByCoins(o) {
		return s.reduceOrder(ctx, tx, o, deltaPaise)
	}
	if err := s.reduceBill(ctx, tx, o, deltaPaise, false); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO weight_credits (order_id, line_no, user_id, store_id, credit_paise) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT DO NOTHING`, o.ID, lineNo, o.UserID, o.StoreID, deltaPaise); err != nil {
		return err
	}
	return jobs.Enqueue(ctx, tx, JobWeightCredit, WeightCreditJob{OrderID: o.ID, LineNo: lineNo},
		jobs.Dedupe("weight:"+o.ID+":"+strconv.Itoa(lineNo)))
}

// CreditWeight gives the coins of one queued weight credit and charges the store. Running it again
// changes nothing.
func (s *Service) CreditWeight(ctx context.Context, orderID string, lineNo int) error {
	return db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var userID, storeID, status string
		var paise int64
		err := tx.QueryRow(ctx, `SELECT user_id::text, store_id::text, credit_paise, status FROM weight_credits
			WHERE order_id::text = $1 AND line_no = $2 FOR UPDATE`, orderID, lineNo).Scan(&userID, &storeID, &paise, &status)
		if db.IsNoRows(err) || (err == nil && status == "credited") {
			return nil
		}
		if err != nil {
			return err
		}
		ref := fmt.Sprintf("weight:%s:%d", orderID, lineNo)
		if err := coins.GrantWeightCredit(ctx, tx, userID, ref, paise); err != nil && !errors.Is(err, coins.ErrAlready) {
			return err
		}
		if _, err := ledger.Post(ctx, tx, orderID,
			ledger.Entry{Account: ledger.StoreDues(storeID), AmountPaise: paise, Memo: "lighter weight given back as coins (" + ref + ")"},
			ledger.Entry{Account: ledger.Coins, AmountPaise: -paise, Memo: "coins for a lighter weight (" + ref + ")"}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE weight_credits SET status = 'credited', credited_at = now() WHERE order_id::text = $1 AND line_no = $2`, orderID, lineNo)
		return err
	})
}

// SweepWeightCredits re-queues credits still waiting after a few minutes (a lost job).
func (s *Service) SweepWeightCredits(ctx context.Context) (int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT order_id::text, line_no FROM weight_credits WHERE status = 'queued' AND created_at < now() - interval '5 minutes' LIMIT 500`)
	if err != nil {
		return 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (WeightCreditJob, error) {
		var j WeightCreditJob
		return j, r.Scan(&j.OrderID, &j.LineNo)
	})
	if err != nil {
		return 0, err
	}
	for _, j := range list {
		if err := s.CreditWeight(ctx, j.OrderID, j.LineNo); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// handleWeightCredit is the worker handler of JobWeightCredit.
func (s *Service) handleWeightCredit(ctx context.Context, raw json.RawMessage) error {
	var j WeightCreditJob
	if err := json.Unmarshal(raw, &j); err != nil || j.OrderID == "" {
		return jobs.Permanent(fmt.Errorf("weight credit payload: %w", err))
	}
	return s.CreditWeight(ctx, j.OrderID, j.LineNo)
}
