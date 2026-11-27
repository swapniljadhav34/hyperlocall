// Package audit records who changed what: every admin change (prices, taxes, payment routes,
// refunds, approvals, settings) and every action of the AI engineer. Records are append-only:
// the database refuses to change or delete them.
//
// Always pass the same transaction as the change itself, so the change and its record are saved
// together (or not at all). Never put secret values or personal data in Before, After or Details;
// name the changed fields instead.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"hyperlocall/internal/db"
)

// Actor kinds used in the audit log.
const (
	ActorAdmin    = "admin"
	ActorCustomer = "customer"
	ActorPartner  = "partner"
	ActorPilot    = "pilot"
	ActorSystem   = "system" // background jobs
	ActorAI       = "ai"     // the AI engineer (Sentinel)
)

// Actor is who made a change.
type Actor struct {
	// Kind is one of the Actor* constants.
	Kind string
	// ID is the person's id (or the job or AI run id).
	ID string
}

// Entry is one audit record.
type Entry struct {
	// Actor is who made the change.
	Actor Actor
	// IP is the caller's address (empty for jobs).
	IP string
	// Action is a short verb: create, update, delete, approve, reject, publish, rollback ...
	Action string
	// Entity is the kind of thing changed, for example "platform_settings" or "store".
	Entity string
	// EntityID identifies the changed thing (may be empty for singletons).
	EntityID string
	// Before and After hold the changed fields (nil = none).
	Before, After any
	// Details holds anything else useful (a reason, a list of changed keys).
	Details any
}

// Log writes one audit record inside the caller's transaction.
func Log(ctx context.Context, q db.Querier, e Entry) error {
	before, err := toJSON(e.Before)
	if err != nil {
		return err
	}
	after, err := toJSON(e.After)
	if err != nil {
		return err
	}
	details, err := toJSON(e.Details)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO audit_log (actor_type, actor_id, action, entity, entity_id, before, after, details, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.Actor.Kind, e.Actor.ID, e.Action, e.Entity, e.EntityID, before, after, details, e.IP)
	return err
}

// toJSON encodes v, turning nil into an empty JSON object.
func toJSON(v any) ([]byte, error) {
	if v == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(v)
}

// Record is one audit entry as shown on the console's audit page.
type Record struct {
	ID        int64           `json:"id"`
	ActorType string          `json:"actor_type"`
	ActorID   string          `json:"actor_id"`
	Action    string          `json:"action"`
	Entity    string          `json:"entity"`
	EntityID  string          `json:"entity_id"`
	Before    json.RawMessage `json:"before"`
	After     json.RawMessage `json:"after"`
	Details   json.RawMessage `json:"details"`
	IP        string          `json:"ip"`
	CreatedAt time.Time       `json:"created_at"`
}

// Filter narrows an audit listing. Empty fields match everything.
type Filter struct {
	Entity   string
	EntityID string
	ActorID  string
	// BeforeID pages backwards: only records with a smaller id (0 = from the newest).
	BeforeID int64
	// Limit is the page size (1..200, default 50).
	Limit int
}

// List returns audit records, newest first.
func List(ctx context.Context, q db.Querier, f Filter) ([]Record, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.BeforeID <= 0 {
		f.BeforeID = 1<<63 - 1
	}
	rows, err := q.Query(ctx, `SELECT id, actor_type, actor_id, action, entity, entity_id, before, after, details, ip, created_at
		FROM audit_log
		WHERE id < $1 AND ($2 = '' OR entity = $2) AND ($3 = '' OR entity_id = $3) AND ($4 = '' OR actor_id = $4)
		ORDER BY id DESC LIMIT $5`, f.BeforeID, f.Entity, f.EntityID, f.ActorID, f.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var r Record
		if err := rows.Scan(&r.ID, &r.ActorType, &r.ActorID, &r.Action, &r.Entity, &r.EntityID,
			&r.Before, &r.After, &r.Details, &r.IP, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
