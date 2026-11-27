package vault

import (
	"context"
	"testing"

	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/testdb"
	"hyperlocall/internal/upload"
)

// TestVaultSealsBindsAndLogs covers sealing, owner checks, record binding and the access log.
func TestVaultSealsBindsAndLogs(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	box, _ := secretbox.New("sensitive-test-key-0123456789abcdefgh")
	v := &Vault{Box: box}
	owner := "11111111-1111-1111-1111-111111111111"
	f := upload.File{Bytes: []byte("%PDF-1.7 secret PAN scan"), ContentType: "application/pdf"}
	a, err := v.Put(ctx, pool, "partner", owner, "pan", f, "user:x")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := v.Put(ctx, pool, "partner", owner, "fssai", upload.File{Bytes: []byte("%PDF-1.7 other"), ContentType: "application/pdf"}, "user:x")

	var raw []byte
	_ = pool.QueryRow(ctx, `SELECT sealed FROM sensitive.documents WHERE id = $1`, a.ID).Scan(&raw)
	if len(raw) == 0 || string(raw) == string(f.Bytes) {
		t.Fatal("SECURITY: document stored in the clear")
	}
	who := Reader{ActorType: "admin", ActorID: "a1", Reason: "review", IP: "10.0.0.1"}
	got, ctype, err := v.Open(ctx, pool, a.ID, "partner", owner, who)
	if err != nil || string(got) != string(f.Bytes) || ctype != "application/pdf" {
		t.Fatalf("open = %q %v", got, err)
	}
	if _, _, err := v.Open(ctx, pool, a.ID, "partner", "22222222-2222-2222-2222-222222222222", who); err == nil {
		t.Fatal("SECURITY: opened a document through another owner")
	}
	// Copy the sealed bytes of document a onto document b: they must not open there.
	_, _ = pool.Exec(ctx, `UPDATE sensitive.documents SET sealed = (SELECT sealed FROM sensitive.documents WHERE id = $1) WHERE id = $2`, a.ID, b.ID)
	if _, _, err := v.Open(ctx, pool, b.ID, "partner", owner, who); err == nil {
		t.Fatal("SECURITY: sealed bytes copied to another row were opened")
	}
	var reads int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM sensitive.access_log`).Scan(&reads)
	if reads != 2 {
		t.Fatalf("access log has %d reads, want 2", reads)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM sensitive.access_log`); err == nil {
		t.Fatal("SECURITY: the access log could be erased")
	}
}
