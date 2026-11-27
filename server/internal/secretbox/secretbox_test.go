package secretbox

import (
	"bytes"
	"strings"
	"testing"
)

// keyA and keyB are two test master keys.
const (
	keyA = "test-key-A-0123456789abcdef0123456789"
	keyB = "test-key-B-0123456789abcdef0123456789"
)

// TestSealOpenRoundTrip checks that a sealed value opens to the same text and hides it.
func TestSealOpenRoundTrip(t *testing.T) {
	b, err := New(keyA)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal("rzp_live_SECRETVALUE123")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "SECRETVALUE") || !strings.HasPrefix(sealed, prefix) {
		t.Fatalf("sealed text reveals the secret: %s", sealed)
	}
	again, _ := b.Seal("rzp_live_SECRETVALUE123")
	if again == sealed {
		t.Fatal("sealing twice gave the same text (nonce reuse)")
	}
	plain, err := b.Open(sealed)
	if err != nil || plain != "rzp_live_SECRETVALUE123" {
		t.Fatalf("open = %q, %v", plain, err)
	}
	if s, _ := b.Seal(""); s != "" {
		t.Fatal("empty secret should stay empty")
	}
}

// TestOpenRefusesTamperingAndWrongKey checks that changed data or another key cannot open a value.
func TestOpenRefusesTamperingAndWrongKey(t *testing.T) {
	a, _ := New(keyA)
	other, _ := New(keyB)
	sealed, _ := a.Seal("secret")
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("opened with the wrong key")
	}
	tampered := sealed[:len(sealed)-2] + "AA"
	if tampered == sealed {
		tampered = sealed[:len(sealed)-2] + "BB"
	}
	if _, err := a.Open(tampered); err == nil {
		t.Fatal("opened changed data")
	}
	if _, err := a.Open("plain-text"); err == nil {
		t.Fatal("opened a value that was never sealed")
	}
	if _, err := a.Open(prefix + "AA"); err == nil {
		t.Fatal("opened a too-short value")
	}
	if _, err := New("short"); err == nil {
		t.Fatal("accepted a short key")
	}
}

// TestBytesAreBoundToTheirRecord checks that sealed files open only for the record they belong to.
func TestBytesAreBoundToTheirRecord(t *testing.T) {
	b, _ := New(keyA)
	doc := []byte("%PDF-1.7 PAN card scan")
	sealed, err := b.SealBytes(doc, "kyc:41")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("PAN card")) {
		t.Fatal("sealed bytes reveal the document")
	}
	if _, err := b.OpenBytes(sealed, "kyc:42"); err == nil {
		t.Fatal("document opened for a different record")
	}
	got, err := b.OpenBytes(sealed, "kyc:41")
	if err != nil || !bytes.Equal(got, doc) {
		t.Fatalf("open = %q, %v", got, err)
	}
}

// TestKeyRotation checks that the old key still opens old values and that they are flagged for re-sealing.
func TestKeyRotation(t *testing.T) {
	old, _ := New(keyA)
	sealedOld, _ := old.Seal("gemini-key-123456")
	rotated, err := NewWithOld(keyB, keyA)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := rotated.Open(sealedOld); err != nil || plain != "gemini-key-123456" {
		t.Fatalf("old value did not open after rotation: %q %v", plain, err)
	}
	if !rotated.NeedsReseal(sealedOld) {
		t.Fatal("old value not flagged for re-sealing")
	}
	sealedNew, _ := rotated.Seal("gemini-key-123456")
	if rotated.NeedsReseal(sealedNew) {
		t.Fatal("new value flagged for re-sealing")
	}
	if _, err := old.Open(sealedNew); err == nil {
		t.Fatal("new value opened with the old key alone")
	}
	if _, err := NewWithOld(keyA, keyA); err == nil {
		t.Fatal("accepted the same key as old and new")
	}
}

// TestHint checks that previews never reveal much of a secret.
func TestHint(t *testing.T) {
	if Hint("") != "" || Hint("short-key") != "••••" {
		t.Fatal("short secrets must not be previewed")
	}
	if got := Hint("sk-ant-api03-abcdefgh9f2c"); got != "sk-a…9f2c" {
		t.Fatalf("hint = %s", got)
	}
}
