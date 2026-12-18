package dispatch

import (
	"context"
	"encoding/json"

	"hyperlocall/internal/db"
	"hyperlocall/internal/pricing"
)

// payTerms reads pilots' own pay terms (set by an admin) for one dispatch round, each pilot once.
type payTerms struct {
	ctx  context.Context
	q    db.Querier
	seen map[string]*pricing.PilotTerms
}

func newPayTerms(ctx context.Context, q db.Querier) *payTerms {
	return &payTerms{ctx: ctx, q: q, seen: map[string]*pricing.PilotTerms{}}
}

// of returns the pilot's own terms (nil = the vehicle's pay).
func (t *payTerms) of(pilotID string) (*pricing.PilotTerms, error) {
	if pilotID == "" {
		return nil, nil
	}
	if v, ok := t.seen[pilotID]; ok {
		return v, nil
	}
	var raw []byte
	err := t.q.QueryRow(t.ctx, `SELECT pay_terms FROM pilots WHERE user_id::text = $1`, pilotID).Scan(&raw)
	if err != nil && !db.IsNoRows(err) {
		return nil, err
	}
	var out *pricing.PilotTerms
	if len(raw) > 0 {
		out = &pricing.PilotTerms{}
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, err
		}
	}
	t.seen[pilotID] = out
	return out, nil
}
