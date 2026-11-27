package settings

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/testdb"
)

// init registers test-only settings (keys start with "test.", so they never clash with real ones).
func init() {
	Register(
		Def{Key: "test.provider", Group: "Test", Kind: KindChoice, Default: "fake", Options: []string{"fake", "real"},
			NotInProduction: []string{"fake"}, Label: "Test provider"},
		Def{Key: "test.api_key", Group: "Test", Kind: KindSecret, Label: "Test API key"},
		Def{Key: "test.min_m", Group: "Test", Kind: KindNumber, Default: "100", Min: 0, Max: 10_000, Label: "Test min"},
		Def{Key: "test.max_m", Group: "Test", Kind: KindNumber, Default: "500", Min: 0, Max: 10_000, Label: "Test max"},
		Def{Key: "test.channels", Group: "Test", Kind: KindList, Default: "inbox", Options: []string{"inbox", "fcm", "fake"},
			NotInProduction: []string{"fake"}, Label: "Test channels"},
	)
	RegisterCheck(func(get Getter, production bool) []string {
		var p []string
		lo, _ := strconv.Atoi(get("test.min_m"))
		hi, _ := strconv.Atoi(get("test.max_m"))
		if hi < lo {
			p = append(p, "Test max must be at least test min")
		}
		if get("test.provider") == "real" && get("test.api_key") == "" {
			p = append(p, "The real test provider needs its API key")
		}
		return p
	})
}

// newStore returns a settings store on a fresh database.
func newStore(t *testing.T, production bool) *Store {
	t.Helper()
	box, err := secretbox.New("settings-test-key-0123456789abcdefghij")
	if err != nil {
		t.Fatal(err)
	}
	return &Store{Pool: testdb.New(t), Box: box, Production: production, MaxAge: time.Millisecond}
}

// TestRegisterRefusesMistakes checks that bad definitions are caught at start-up.
func TestRegisterRefusesMistakes(t *testing.T) {
	bad := []Def{
		{Key: "nodot", Group: "G", Label: "L", Kind: KindText},
		{Key: "test.provider", Group: "G", Label: "L", Kind: KindText},                         // duplicate
		{Key: "x.y", Group: "G", Label: "L", Kind: KindNumber, Default: "5", Min: 10, Max: 20}, // default out of range
		{Key: "x.z", Group: "", Label: "L", Kind: KindText},                                    // no group
	}
	for _, d := range bad {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Register accepted %+v", d)
				}
			}()
			Register(d)
		}()
	}
}

// TestSaveValidatesAndSeals checks value checks, multi-setting checks, sealing and the audit diff.
func TestSaveValidatesAndSeals(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()

	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.min_m", Value: "99999"}}, "owner"); err == nil {
		t.Fatal("out-of-range number saved")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "no.such", Value: "1"}}, "owner"); err == nil {
		t.Fatal("unknown key saved")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.provider", Value: "real"}}, "owner"); err == nil ||
		!strings.Contains(err.Error(), "API key") {
		t.Fatalf("multi-setting rule not applied: %v", err)
	}

	changed, err := s.Save(ctx, s.Pool, []Change{
		{Key: "test.provider", Value: "real"},
		{Key: "test.api_key", Value: "live-key-ABCDEFGH-1234"},
	}, "owner")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changed {
		if strings.Contains(c.Before+c.After, "ABCDEFGH") {
			t.Fatal("secret value appears in the audit diff")
		}
	}
	s.Invalidate()
	if s.Secret("test.api_key") != "live-key-ABCDEFGH-1234" || s.Text("test.provider") != "real" {
		t.Fatal("saved values not read back")
	}

	// The database holds only the sealed form.
	var sealed, value string
	_ = s.Pool.QueryRow(ctx, `SELECT sealed, value FROM platform_settings WHERE key = 'test.api_key'`).Scan(&sealed, &value)
	if value != "" || sealed == "" || strings.Contains(sealed, "ABCDEFGH") {
		t.Fatalf("secret stored in the clear: value=%q sealed=%q", value, sealed)
	}

	// The console view never carries the secret.
	for _, v := range s.Views() {
		if v.Key == "test.api_key" {
			if v.Value != "" || !v.Saved || strings.Contains(v.Hint, "ABCDEFGH") {
				t.Fatalf("console view leaks the secret: %+v", v)
			}
		}
	}

	// A blank secret field keeps the saved key; Clear removes it.
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.api_key", Value: ""}}, "owner"); err != nil {
		t.Fatal(err)
	}
	s.Invalidate()
	if s.Secret("test.api_key") == "" {
		t.Fatal("blank field removed the saved key")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.provider", Value: "fake"}, {Key: "test.api_key", Clear: true}}, "owner"); err != nil {
		t.Fatal(err)
	}
	s.Invalidate()
	if s.Secret("test.api_key") != "" {
		t.Fatal("Clear did not remove the key")
	}
}

// TestProductionRefusesTestValues checks that fake providers cannot be saved or kept on a live server.
func TestProductionRefusesTestValues(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()

	// The built-in default is "fake", so a fresh live server must report it.
	problems := s.ProductionProblems()
	if len(problems) == 0 || !strings.Contains(strings.Join(problems, " "), "test.provider") {
		t.Fatalf("fake default not reported: %v", problems)
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.provider", Value: "fake"}}, "owner"); err == nil {
		t.Fatal("fake provider saved in production")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.channels", Value: "inbox,fake"}}, "owner"); err == nil {
		t.Fatal("fake channel saved in production")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.provider", Value: "real"}, {Key: "test.api_key", Value: "k-0123456789abcdef"}}, "owner"); err != nil {
		t.Fatal(err)
	}
	s.Invalidate()
	if p := s.ProductionProblems(); len(p) != 0 {
		t.Fatalf("problems remain after fixing: %v", p)
	}
}

// TestSeedsAndDefaults checks the order: saved value, then environment seed, then default.
func TestSeedsAndDefaults(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	if s.Int("test.min_m") != 100 {
		t.Fatal("default not used")
	}
	s.Seeds = map[string]string{"test.min_m": "150"}
	if s.Int("test.min_m") != 150 {
		t.Fatal("seed not used")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.min_m", Value: "120"}}, "owner"); err != nil {
		t.Fatal(err)
	}
	s.Invalidate()
	if s.Int("test.min_m") != 120 {
		t.Fatal("saved value not used")
	}
	if _, err := s.Save(ctx, s.Pool, []Change{{Key: "test.min_m", Clear: true}}, "owner"); err != nil {
		t.Fatal(err)
	}
	s.Invalidate()
	if s.Int("test.min_m") != 150 {
		t.Fatal("clear did not fall back to the seed")
	}
}

// TestSecretsNeedTheBox checks that secrets cannot be saved without an encryption key.
func TestSecretsNeedTheBox(t *testing.T) {
	s := newStore(t, false)
	s.Box = nil
	if _, err := s.Save(context.Background(), s.Pool, []Change{{Key: "test.api_key", Value: "k-0123456789"}}, "owner"); err == nil {
		t.Fatal("secret saved without an encryption key")
	}
}
