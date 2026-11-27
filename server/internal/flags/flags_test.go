package flags

import (
	"context"
	"errors"
	"testing"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/testdb"
)

// TestFlags checks defaults, unknown switches, changes with audit, and the cache refresh.
func TestFlags(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	f := &Flags{Pool: pool}

	if err := EnsureDefaults(ctx, pool, []Default{
		{Key: "gift_cards", Enabled: false, Description: "Gift cards (off until the lawyer clears them)"},
		{Key: "cash_on_delivery", Enabled: true, Description: "Cash to the pilot"},
	}); err != nil {
		t.Fatal(err)
	}
	if f.Enabled(ctx, "gift_cards") || !f.Enabled(ctx, "cash_on_delivery") {
		t.Fatal("defaults not applied")
	}
	if f.Enabled(ctx, "no_such_switch") {
		t.Fatal("unknown switch reads as on")
	}

	owner := audit.Actor{Kind: audit.ActorAdmin, ID: "owner-1"}
	if err := f.Set(ctx, "gift_cards", true, owner, "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if !f.Enabled(ctx, "gift_cards") {
		t.Fatal("change not visible after Set")
	}
	if err := f.Set(ctx, "no_such_switch", true, owner, ""); !errors.Is(err, ErrUnknownFlag) {
		t.Fatalf("unknown switch set: %v", err)
	}
	recs, _ := audit.List(ctx, pool, audit.Filter{Entity: "feature_flag", EntityID: "gift_cards"})
	if len(recs) != 1 || string(recs[0].Before) != `{"enabled": false}` {
		t.Fatalf("audit = %+v", recs)
	}

	// Running EnsureDefaults again must not undo the owner's change.
	_ = EnsureDefaults(ctx, pool, []Default{{Key: "gift_cards", Enabled: false, Description: "Gift cards"}})
	f.Invalidate()
	if !f.Enabled(ctx, "gift_cards") {
		t.Fatal("EnsureDefaults overwrote the owner's choice")
	}
	list, _ := f.List(ctx)
	if len(list) != 2 || list[0].Key != "cash_on_delivery" {
		t.Fatalf("list = %+v", list)
	}
}

// TestFlagsFailClosed checks that a database that was never reachable turns everything off.
func TestFlagsFailClosed(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	_ = EnsureDefaults(ctx, pool, []Default{{Key: "on_switch", Enabled: true}})
	pool.Close()
	f := &Flags{Pool: pool}
	if f.Enabled(ctx, "on_switch") {
		t.Fatal("switch read as on with no database and no cache")
	}
}
