package pricing

// Cut is what HyperLocall gives back to a store when part of an order's items is taken off (out of
// stock, a refused substitution, a lighter weight, or a return): its commission on that part, the GST
// on that commission and the 194-O TDS. The fixed fee and the platform's own fees are not given back
// (the order still happened). (CA)
type Cut struct {
	// CommissionPaise is the commission given back.
	CommissionPaise int64
	// CommissionGSTPaise is the GST on that commission.
	CommissionGSTPaise int64
	// TDSPaise is the TDS estimate on the bill given back.
	TDSPaise int64
	// GrossPaise is the part of the seller's gross sales (with goods GST) that was taken off.
	GrossPaise int64
}

// DuesPaise is how much the store's dues fall by.
func (c Cut) DuesPaise() int64 { return c.CommissionPaise + c.CommissionGSTPaise + c.TDSPaise }

// Minus returns c - o, part by part (the cut between two totals).
func (c Cut) Minus(o Cut) Cut {
	return Cut{CommissionPaise: c.CommissionPaise - o.CommissionPaise, CommissionGSTPaise: c.CommissionGSTPaise - o.CommissionGSTPaise,
		TDSPaise: c.TDSPaise - o.TDSPaise, GrossPaise: c.GrossPaise - o.GrossPaise}
}

// Reversal returns the cut for removedPaise taken off an order whose items were worth itemTotalPaise
// on the bill, in proportion. removedPaise is the running total (everything taken off so far), so the
// cut for one more removal is Reversal(after) - Reversal(before), and taking everything off gives back
// exactly the whole commission, its GST and the TDS (no rounding drift).
func Reversal(s Settlement, itemTotalPaise, removedPaise int64) Cut {
	if itemTotalPaise <= 0 || removedPaise <= 0 {
		return Cut{}
	}
	removed := min(removedPaise, itemTotalPaise)
	// part is x in proportion to the removed share (rounded down: the store is never given back more).
	part := func(x int64) int64 { return x * removed / itemTotalPaise }
	return Cut{
		CommissionPaise:    part(s.CommissionPaise),
		CommissionGSTPaise: part(s.CommissionGSTPaise),
		TDSPaise:           part(s.TDSPaise),
		GrossPaise:         part(s.StoreGrossPaise + s.GoodsGSTPaise),
	}
}

// Share returns x in proportion to part of whole (rounded down); 0 when whole is not positive. It is
// used to give back a share of an amount worked out later (the TDS at delivery).
func Share(x, part, whole int64) int64 {
	if whole <= 0 || part <= 0 {
		return 0
	}
	return x * min(part, whole) / whole
}
