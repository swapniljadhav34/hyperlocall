package partners

// FSSAI gate (Food Safety and Standards Act 2006, section 31): a store that sells food or
// essentials must hold a valid FSSAI licence or registration (the store's own, or its business's).
// Without one it does not sell (a sell check), cannot open, cannot be approved, and cannot list
// food or essentials items (package catalog).

import (
	"context"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// FSSAIServices are the services whose stores must hold a valid FSSAI licence.
var FSSAIServices = []string{"food", "essentials"}

// fssaiValidSQL is true when store st (alias) has a verified, unexpired FSSAI licence.
const fssaiValidSQL = `EXISTS (SELECT 1 FROM partner_licences pl WHERE pl.kind = 'fssai' AND pl.status = 'verified'
	AND (pl.expires_on IS NULL OR pl.expires_on > current_date)
	AND (pl.store_id = st.id OR (pl.store_id IS NULL AND pl.partner_id = st.partner_id)))`

// FSSAIGap says why a store may not sell food or essentials ("" = it may, or it sells neither).
func FSSAIGap(ctx context.Context, q db.Querier, storeID string) (string, error) {
	var needs, has bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_services ss WHERE ss.store_id = st.id AND ss.service_key = ANY($2)),
		`+fssaiValidSQL+` FROM stores st WHERE st.id::text = $1`, storeID, FSSAIServices).Scan(&needs, &has)
	if db.IsNoRows(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if needs && !has {
		return "FSSAI licence missing or expired", nil
	}
	return "", nil
}

// HasFSSAI reports whether a store has a valid FSSAI licence.
func HasFSSAI(ctx context.Context, q db.Querier, storeID string) (bool, error) {
	var has bool
	err := q.QueryRow(ctx, `SELECT `+fssaiValidSQL+` FROM stores st WHERE st.id::text = $1`, storeID).Scan(&has)
	if db.IsNoRows(err) {
		return false, nil
	}
	return has, err
}

// errFSSAI is the refusal for a food or essentials store without a valid licence.
var errFSSAI = httpx.Unprocessable("fssai_required", "A valid FSSAI licence is needed to sell food or essentials. Upload it and wait for HyperLocall to verify it.")

// RequireFSSAI refuses when a store selling food or essentials has no valid FSSAI licence.
func RequireFSSAI(ctx context.Context, q db.Querier, storeID string) error {
	gap, err := FSSAIGap(ctx, q, storeID)
	if err != nil {
		return err
	}
	if gap != "" {
		return errFSSAI
	}
	return nil
}

// RequireFSSAIFor refuses listing an item of serviceKey for a store without a valid FSSAI licence.
func RequireFSSAIFor(ctx context.Context, q db.Querier, storeID, serviceKey string) error {
	needs := false
	for _, k := range FSSAIServices {
		needs = needs || k == serviceKey
	}
	if !needs {
		return nil
	}
	has, err := HasFSSAI(ctx, q, storeID)
	if err != nil {
		return err
	}
	if !has {
		return errFSSAI
	}
	return nil
}

func init() { RegisterSellCheck(FSSAIGap) }
