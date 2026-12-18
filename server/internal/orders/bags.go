package orders

// Multi-bag handover. When a store marks an order ready it records the QR label of every bag it
// packed (POST /v1/partner/orders/{id}/ready, body {"bag_qrs":[...]}). The pilot must scan every one
// of them at pickup; a partial or wrong scan is refused with 422 bag_scan_incomplete before the
// order moves to picked_up ("out for delivery"), so no bag is left behind at the counter.
//
// The refusal says how many bags were expected, scanned and missing, and which scanned labels do
// not belong to the order, but never the expected labels themselves: a pilot could otherwise copy
// them instead of scanning.

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// MaxBags is the most bags one order may have.
const MaxBags = 20

// bagQRRe is a bag label: 6 to 40 capital letters, digits and dashes.
var bagQRRe = regexp.MustCompile(`^[A-Z0-9-]{6,40}$`)

// NormalizeBags trims and upper-cases bag labels and checks them: each well formed and listed once,
// at most MaxBags, and at least one when need is true.
func NormalizeBags(in []string, need bool) ([]string, error) {
	if len(in) > MaxBags {
		return nil, httpx.Unprocessable("bad_bags", "An order has at most 20 bags.")
	}
	out := make([]string, 0, len(in))
	for _, q := range in {
		q = strings.ToUpper(strings.TrimSpace(q))
		if !bagQRRe.MatchString(q) {
			return nil, httpx.Unprocessable("bad_bags", "Scan the bag label again (6 to 40 letters, digits or dashes).")
		}
		if slices.Contains(out, q) {
			return nil, httpx.Unprocessable("bad_bags", "Each bag is scanned once.")
		}
		out = append(out, q)
	}
	if need && len(out) == 0 {
		return nil, httpx.Unprocessable("bags_needed", "Scan the label of every bag you packed.")
	}
	slices.Sort(out)
	return out, nil
}

// BagScan compares the labels a pilot scanned with the bags the store packed.
type BagScan struct {
	Expected int      `json:"expected"`
	Scanned  int      `json:"scanned"`
	Missing  int      `json:"missing"`
	Unknown  []string `json:"unknown"`
}

// Complete reports whether every bag was scanned and nothing else.
func (b BagScan) Complete() bool { return b.Missing == 0 && len(b.Unknown) == 0 }

// CompareBags compares the packed set with the scanned set (both normalised).
func CompareBags(expected, scanned []string) BagScan {
	out := BagScan{Expected: len(expected), Scanned: len(scanned), Unknown: []string{}}
	for _, q := range expected {
		if !slices.Contains(scanned, q) {
			out.Missing++
		}
	}
	for _, q := range scanned {
		if !slices.Contains(expected, q) {
			out.Unknown = append(out.Unknown, q)
		}
	}
	return out
}

// CheckBagScan refuses a pickup whose scan does not match the order's bags exactly, and records the
// scan when it does. Orders packed without bag labels (parcels, orders packed before labels were
// required) are not checked.
func CheckBagScan(ctx context.Context, tx pgx.Tx, orderID string, scanned []string) error {
	var expected []string
	err := tx.QueryRow(ctx, `SELECT bag_qrs FROM orders WHERE id::text = $1 FOR UPDATE`, orderID).Scan(&expected)
	if db.IsNoRows(err) {
		return httpx.NotFound("Order not found.")
	}
	if err != nil {
		return err
	}
	if len(expected) == 0 {
		return nil
	}
	norm, err := NormalizeBags(scanned, true)
	if err != nil {
		return err
	}
	res := CompareBags(expected, norm)
	if !res.Complete() {
		return &httpx.Error{Status: 422, Code: "bag_scan_incomplete", Message: "Scan every bag of this order (and only its bags) before leaving.",
			Details: map[string]any{"expected": res.Expected, "scanned": res.Scanned, "missing": res.Missing, "unknown": res.Unknown}}
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET scanned_bag_qrs = $2 WHERE id::text = $1`, orderID, norm)
	return err
}
