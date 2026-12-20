package notify

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestFCMLive checks a real Firebase service account key (skipped without one): the key is read and
// Google gives an access token for sending pushes. No push is sent.
//
//	HL_TEST_FCM_JSON=<full path to deploy/secrets/fcm.json> go test ./internal/notify -run TestFCMLive -v
func TestFCMLive(t *testing.T) {
	path := os.Getenv("HL_TEST_FCM_JSON")
	if path == "" {
		t.Skip("HL_TEST_FCM_JSON is not set")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read the key file: %v", err)
	}
	f, err := NewFCM(raw)
	if err != nil {
		t.Fatalf("the key file is not a usable service account: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := f.Check(ctx); err != nil {
		t.Fatalf("Google refused the key: %v", err)
	}
	t.Logf("Firebase key works for project %s", f.projectID)
}
