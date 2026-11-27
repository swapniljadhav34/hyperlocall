package config

import (
	"strings"
	"testing"
)

// goodProduction returns a production configuration that should pass every check.
func goodProduction() *Config {
	return &Config{
		AppEnv:                 EnvProduction,
		HTTPAddr:               ":8080",
		PublicBaseURL:          "https://api.example.in",
		AllowedOrigins:         []string{"https://admin.example.in"},
		WebAppOrigins:          map[string]string{"admin": "https://admin.example.in"},
		DatabaseURL:            "postgres://hl_app:Very-Long-Random-Pass@db:5432/hl?sslmode=require",
		DBMaxConns:             20,
		CacheDriver:            "redis",
		RedisURL:               "redis://valkey:6379/0",
		JWTSecret:              []byte("jwt-0123456789abcdef0123456789abcdef"),
		OTPSecret:              []byte("otp-0123456789abcdef0123456789abcdef"),
		AccessTokenTTL:         15 * 60e9,
		RefreshTokenTTL:        60 * 24 * 3600e9,
		SettingsEncryptionKey:  "set-0123456789abcdef0123456789abcdef",
		SensitiveEncryptionKey: "sen-0123456789abcdef0123456789abcdef",
		SMSDriver:              "msg91",
		PaymentsProvider:       "live",
		MapsProvider:           "google",
		MandatesProvider:       "bank",
		PayoutsProvider:        "bank_file",
		MediaBaseURL:           "https://media.example.in",
		WorkerConcurrency:      8,
	}
}

// TestProductionAcceptsSafeConfig checks that a properly set-up live server can start.
func TestProductionAcceptsSafeConfig(t *testing.T) {
	if err := goodProduction().Validate(); err != nil {
		t.Fatalf("safe production config refused: %v", err)
	}
}

// TestProductionRefusesEachUnsafeValue changes one value at a time and checks that production
// refuses to start, naming the problem.
func TestProductionRefusesEachUnsafeValue(t *testing.T) {
	cases := []struct {
		name   string
		change func(c *Config)
		want   string
	}{
		{"short jwt secret", func(c *Config) { c.JWTSecret = []byte("short") }, "JWT_SECRET"},
		{"dev otp secret", func(c *Config) { c.OTPSecret = []byte(devSecretPrefix + "-0123456789abcdef0123456789") }, "OTP_SECRET"},
		{"dev settings key", func(c *Config) { c.SettingsEncryptionKey = devSecretPrefix + "-insecure-settings-key-change-me-please" }, "SETTINGS_ENCRYPTION_KEY"},
		{"weak sensitive key", func(c *Config) { c.SensitiveEncryptionKey = "x" }, "SENSITIVE_ENCRYPTION_KEY"},
		{"same keys", func(c *Config) { c.SensitiveEncryptionKey = c.SettingsEncryptionKey }, "must be different"},
		{"printed otps", func(c *Config) { c.SMSDriver = "console" }, "SMS_DRIVER"},
		{"fake sms", func(c *Config) { c.SMSDriver = "fake" }, "SMS_DRIVER"},
		{"fake payments", func(c *Config) { c.PaymentsProvider = "fake" }, "PAYMENTS_PROVIDER"},
		{"fake maps", func(c *Config) { c.MapsProvider = "fake" }, "MAPS_PROVIDER"},
		{"fake mandates", func(c *Config) { c.MandatesProvider = "fake" }, "MANDATES_PROVIDER"},
		{"fake payouts", func(c *Config) { c.PayoutsProvider = "fake" }, "PAYOUTS_PROVIDER"},
		{"memory cache", func(c *Config) { c.CacheDriver = "memory" }, "CACHE_DRIVER"},
		{"http public url", func(c *Config) { c.PublicBaseURL = "http://api.example.in" }, "PUBLIC_BASE_URL"},
		{"http media url", func(c *Config) { c.MediaBaseURL = "http://media.example.in" }, "MEDIA_BASE_URL"},
		{"wildcard origin", func(c *Config) { c.AllowedOrigins = []string{"*"} }, "ALLOWED_ORIGINS"},
		{"web app origin not allowed", func(c *Config) { c.WebAppOrigins = map[string]string{"admin": "https://other.example.in"} }, "WEB_APP_ORIGINS"},
		{"dev database password", func(c *Config) { c.DatabaseURL = "postgres://hyperlocall:hyperlocall@db/hl" }, "DATABASE_URL"},
		{"weak old key", func(c *Config) { c.SettingsEncryptionKeyOld = "short" }, "SETTINGS_ENCRYPTION_KEY_OLD"},
		{"short bootstrap password", func(c *Config) { c.AdminBootstrapPassword = "short" }, "ADMIN_BOOTSTRAP_PASSWORD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := goodProduction()
			tc.change(c)
			err := c.Validate()
			if err == nil {
				t.Fatalf("unsafe production config was accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

// TestDevelopmentDefaultsLoad checks that the built-in defaults start on a developer's PC but
// are refused as a whole in production.
func TestDevelopmentDefaultsLoad(t *testing.T) {
	t.Setenv("APP_ENV", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("development defaults refused: %v", err)
	}
	c.AppEnv = EnvProduction
	err = c.Validate()
	if err == nil {
		t.Fatal("development defaults accepted in production")
	}
	for _, want := range []string{"JWT_SECRET", "SMS_DRIVER", "PAYMENTS_PROVIDER", "CACHE_DRIVER", "PUBLIC_BASE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("production error does not mention %s", want)
		}
	}
}

// TestEnvParsing checks the small environment readers.
func TestEnvParsing(t *testing.T) {
	t.Setenv("X_LIST", " a, ,b ,c")
	if got := listEnv("X_LIST", ""); strings.Join(got, "|") != "a|b|c" {
		t.Errorf("listEnv = %v", got)
	}
	t.Setenv("X_PAIRS", "admin=https://a/ ,bad, =x,partner=https://p")
	got := pairsEnv("X_PAIRS", "")
	if len(got) != 2 || got["admin"] != "https://a" || got["partner"] != "https://p" {
		t.Errorf("pairsEnv = %v", got)
	}
	t.Setenv("X_INT", "abc")
	if _, err := intEnv("X_INT", 1); err == nil {
		t.Error("intEnv accepted text")
	}
	t.Setenv("X_DUR", "5")
	if _, err := durationEnv("X_DUR", 0); err == nil {
		t.Error("durationEnv accepted a number without a unit")
	}
	t.Setenv("X_BOOL", "Off")
	if boolEnv("X_BOOL", true) {
		t.Error("boolEnv(Off) = true")
	}
}
