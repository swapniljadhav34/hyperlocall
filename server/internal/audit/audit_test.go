package audit

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/testdb"
)

// TestLogListAndAppendOnly checks writing, filtering, rollback together with the change, and that
// the database refuses to edit or delete history.
func TestLogListAndAppendOnly(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	owner := Actor{Kind: ActorAdmin, ID: "admin-1"}

	if err := Log(ctx, pool, Entry{Actor: owner, IP: "10.0.0.1", Action: "update", Entity: "store", EntityID: "7",
		Before: map[string]any{"commission_bp": 800}, After: map[string]any{"commission_bp": 900}}); err != nil {
		t.Fatal(err)
	}
	if err := Log(ctx, pool, Entry{Actor: Actor{Kind: ActorAI, ID: "run-3"}, Action: "restart", Entity: "service", EntityID: "worker"}); err != nil {
		t.Fatal(err)
	}
	// A record written in a rolled-back transaction disappears with the change.
	_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_ = Log(ctx, tx, Entry{Actor: owner, Action: "delete", Entity: "store", EntityID: "8"})
		return errors.New("roll back")
	})

	all, err := List(ctx, pool, Filter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list = %d, %v", len(all), err)
	}
	if all[0].ActorType != ActorAI {
		t.Fatal("records are not newest first")
	}
	stores, _ := List(ctx, pool, Filter{Entity: "store", EntityID: "7"})
	if len(stores) != 1 || string(stores[0].After) != `{"commission_bp": 900}` {
		t.Fatalf("filtered list = %+v", stores)
	}
	paged, _ := List(ctx, pool, Filter{BeforeID: all[0].ID})
	if len(paged) != 1 || paged[0].ID != all[1].ID {
		t.Fatal("paging backwards failed")
	}

	if _, err := pool.Exec(ctx, `UPDATE audit_log SET actor_id = 'someone-else'`); !db.IsCheckViolation(err) {
		t.Fatalf("audit log could be edited: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_log`); !db.IsCheckViolation(err) {
		t.Fatalf("audit log could be deleted: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE audit_log`); !db.IsCheckViolation(err) {
		t.Fatalf("audit log could be truncated: %v", err)
	}
}
