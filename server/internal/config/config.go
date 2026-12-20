// Package config loads the HyperLocall server's start-up settings from environment variables.
//
// Every setting has a safe default for a developer's own PC. When APP_ENV is "production",
// Validate() refuses to start the server if anything is unsafe: weak or default secrets, plain
// http addresses, the in-memory cache, printed OTPs, or any fake provider (payments, SMS, maps,
// mandates, payouts). Business settings (fees, limits, provider keys) live in the admin console
// (package settings); the provider values here and any HL_SET_<KEY> variable only seed them
// (settings.EnvSeeds), so a fresh live server can start before anyone opens the console.
package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The three environments the server knows.
const (
	EnvDevelopment = "development" // a developer's own PC
	EnvTest        = "test"        // automated tests and staging with fake providers
	EnvProduction  = "production"  // the live server: strict rules apply
)

// minSecretLength is the shortest secret accepted in production, in characters.
const minSecretLength = 32

// devSecretPrefix starts every built-in development secret, so production can recognise and
// refuse them even if someone copies a development .env file to the live server.
const devSecretPrefix = "dev-only"

// Config holds every start-up setting. It is built once and then passed (read-only) to the
// parts of the server that need it.
type Config struct {
	// AppEnv is "development", "test" or "production".
	AppEnv string
	// HTTPAddr is the address the API listens on, for example ":8080".
	HTTPAddr string
	// PublicBaseURL is the public address of the API, used to build callback links.
	PublicBaseURL string
	// AllowedOrigins lists the web origins allowed to call the API from a browser (CORS).
	AllowedOrigins []string
	// WebAppOrigins binds each web app to its one origin (customer, partner, admin → origin).
	// A web app's refresh cookie is accepted only from its own origin, so a script injected into
	// one site can never use another app's session (for example the admin console's).
	WebAppOrigins map[string]string

	// DatabaseURL is the PostgreSQL (with PostGIS) connection string.
	DatabaseURL string
	// DBMaxConns limits how many database connections this process may open.
	DBMaxConns int32
	// RunMigrations makes the server apply database migrations on start-up.
	RunMigrations bool

	// CacheDriver is "memory" (one process, development only) or "redis" (Valkey or Redis).
	CacheDriver string
	// RedisURL is the Valkey/Redis address used when CacheDriver is "redis".
	RedisURL string

	// JWTSecret signs login (access) tokens. Long and random in production.
	JWTSecret []byte
	// OTPSecret is mixed into stored OTP hashes so a database leak does not reveal codes.
	OTPSecret []byte
	// AccessTokenTTL is how long an access token stays valid (15 minutes by default).
	AccessTokenTTL time.Duration
	// RefreshTokenTTL is how long an unused refresh token stays valid (60 days, rolling).
	RefreshTokenTTL time.Duration

	// SettingsEncryptionKey seals secrets saved from the admin console (payment keys, AI keys).
	// It lives only in the server environment, never in the database.
	SettingsEncryptionKey string
	// SettingsEncryptionKeyOld is the previous key while a key rotation is in progress, so values
	// sealed with it can still be opened (and re-sealed with the new key). Empty normally.
	SettingsEncryptionKeyOld string
	// SensitiveEncryptionKey seals health and identity data (prescriptions, KYC documents). It is
	// a different key from SettingsEncryptionKey, so one leaked key never opens both kinds of data.
	SensitiveEncryptionKey string
	// HealthEncryptionKey seals prescriptions (health data, DPDP). It is separate from the KYC key, so
	// one leaked key never opens both identity and health data.
	HealthEncryptionKey string

	// Starting values for provider choices in the admin console (used only until the owner saves
	// them). Each one has a "fake" choice for tests that production refuses.
	SMSDriver        string // off (no SMS: codes go by Telegram), console (prints codes; development only), fake (tests), msg91
	PaymentsProvider string // fake (tests only) or live (real providers configured in the console)
	MapsProvider     string // fake (tests only), own (our OSRM; no paid address search), ola or google
	MandatesProvider string // fake (tests only) or bank
	PayoutsProvider  string // fake (tests only), bank_file or bank_api

	// MediaBaseURL is the public address prefix for uploaded files (the CDN in production).
	MediaBaseURL string
	// MediaDir is where uploaded files are kept when the media storage setting is "local"
	// (development, tests and staging; production stores them in R2).
	MediaDir string

	// TrustProxyHeaders makes the server read the real client IP from X-Forwarded-For.
	// Only enable this when the API sits behind a trusted proxy (Caddy).
	TrustProxyHeaders bool

	// AdminBootstrapEmail and AdminBootstrapPassword create the first admin account on an empty
	// database. Leave them empty after the first start.
	AdminBootstrapEmail    string
	AdminBootstrapPassword string

	// RunWorkers makes this process also run background jobs (true for the single-VM launch).
	RunWorkers bool
	// WorkerConcurrency is how many background jobs one process runs at once.
	WorkerConcurrency int
}

// IsProduction reports whether the server runs with the live-server rules.
func (c *Config) IsProduction() bool { return c.AppEnv == EnvProduction }

// Load reads all settings from the environment and returns a Config.
// It does not validate; call Validate afterwards.
func Load() (*Config, error) {
	accessTTL, err := durationEnv("ACCESS_TOKEN_TTL", 15*time.Minute)
	if err != nil {
		return nil, err
	}
	refreshTTL, err := durationEnv("REFRESH_TOKEN_TTL", 60*24*time.Hour)
	if err != nil {
		return nil, err
	}
	maxConns, err := intEnv("DB_MAX_CONNS", 20)
	if err != nil {
		return nil, err
	}
	workers, err := intEnv("WORKER_CONCURRENCY", 8)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		AppEnv:                   strEnv("APP_ENV", EnvDevelopment),
		HTTPAddr:                 strEnv("HTTP_ADDR", ":8080"),
		PublicBaseURL:            strings.TrimRight(strEnv("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		AllowedOrigins:           listEnv("ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:5174,http://localhost:5175,http://localhost:5176,http://localhost:5177"),
		WebAppOrigins:            pairsEnv("WEB_APP_ORIGINS", "customer=http://localhost:5173,partner=http://localhost:5174|http://localhost:5175|http://localhost:5176,admin=http://localhost:5175|http://localhost:5176"),
		DatabaseURL:              strEnv("DATABASE_URL", "postgres://hyperlocall:hyperlocall@localhost:55440/hyperlocall?sslmode=disable"),
		DBMaxConns:               int32(maxConns),
		RunMigrations:            boolEnv("RUN_MIGRATIONS", true),
		CacheDriver:              strEnv("CACHE_DRIVER", "memory"),
		RedisURL:                 strEnv("REDIS_URL", "redis://localhost:6390/0"),
		JWTSecret:                []byte(strEnv("JWT_SECRET", devSecretPrefix+"-insecure-jwt-secret-change-me-please")),
		OTPSecret:                []byte(strEnv("OTP_SECRET", devSecretPrefix+"-insecure-otp-secret-change-me-please")),
		AccessTokenTTL:           accessTTL,
		RefreshTokenTTL:          refreshTTL,
		SettingsEncryptionKey:    strEnv("SETTINGS_ENCRYPTION_KEY", devSecretPrefix+"-insecure-settings-key-change-me-please"),
		SettingsEncryptionKeyOld: os.Getenv("SETTINGS_ENCRYPTION_KEY_OLD"),
		SensitiveEncryptionKey:   strEnv("SENSITIVE_ENCRYPTION_KEY", devSecretPrefix+"-insecure-sensitive-key-change-me-please"),
		HealthEncryptionKey:      strEnv("HEALTH_ENCRYPTION_KEY", devSecretPrefix+"-insecure-health-key-change-me-please-now"),
		SMSDriver:                strEnv("SMS_DRIVER", "console"),
		PaymentsProvider:         strEnv("PAYMENTS_PROVIDER", "fake"),
		MapsProvider:             strEnv("MAPS_PROVIDER", "fake"),
		MandatesProvider:         strEnv("MANDATES_PROVIDER", "fake"),
		PayoutsProvider:          strEnv("PAYOUTS_PROVIDER", "fake"),
		MediaBaseURL:             strings.TrimRight(strEnv("MEDIA_BASE_URL", "http://localhost:8080/media"), "/"),
		MediaDir:                 strEnv("MEDIA_DIR", "data/media"),
		TrustProxyHeaders:        boolEnv("TRUST_PROXY_HEADERS", false),
		AdminBootstrapEmail:      os.Getenv("ADMIN_BOOTSTRAP_EMAIL"),
		AdminBootstrapPassword:   os.Getenv("ADMIN_BOOTSTRAP_PASSWORD"),
		RunWorkers:               boolEnv("RUN_WORKERS", true),
		WorkerConcurrency:        workers,
	}
	return cfg, nil
}

// Validate checks that the settings make sense. In production it is strict: any unsafe or
// missing value stops the server from starting, with every problem listed at once.
func (c *Config) Validate() error {
	var problems []string
	add := func(msg string) { problems = append(problems, msg) }

	if !slices.Contains([]string{EnvDevelopment, EnvTest, EnvProduction}, c.AppEnv) {
		add("APP_ENV must be development, test or production")
	}
	if !slices.Contains([]string{"memory", "redis"}, c.CacheDriver) {
		add("CACHE_DRIVER must be memory or redis")
	}
	if c.DBMaxConns < 2 || c.DBMaxConns > 500 {
		add("DB_MAX_CONNS must be between 2 and 500")
	}
	if c.WorkerConcurrency < 1 || c.WorkerConcurrency > 64 {
		add("WORKER_CONCURRENCY must be between 1 and 64")
	}
	if c.AccessTokenTTL < time.Minute || c.AccessTokenTTL > time.Hour {
		add("ACCESS_TOKEN_TTL must be between 1m and 1h")
	}
	if c.RefreshTokenTTL < time.Hour || c.RefreshTokenTTL > 180*24*time.Hour {
		add("REFRESH_TOKEN_TTL must be between 1h and 4320h (180 days)")
	}

	if c.IsProduction() {
		// Weak or development secrets.
		secrets := map[string]string{
			"JWT_SECRET":               string(c.JWTSecret),
			"OTP_SECRET":               string(c.OTPSecret),
			"SETTINGS_ENCRYPTION_KEY":  c.SettingsEncryptionKey,
			"SENSITIVE_ENCRYPTION_KEY": c.SensitiveEncryptionKey,
			"HEALTH_ENCRYPTION_KEY":    c.HealthEncryptionKey,
		}
		for _, name := range sortedKeys(secrets) {
			if weakSecret(secrets[name]) {
				add(name + " must be at least 32 random characters in production (not a development value)")
			}
		}
		if c.SettingsEncryptionKeyOld != "" && weakSecret(c.SettingsEncryptionKeyOld) {
			add("SETTINGS_ENCRYPTION_KEY_OLD, when set, must be a real (not development) key")
		}
		// No two secrets may be the same: one leak must never open two locks.
		seen := map[string]string{}
		for _, name := range sortedKeys(secrets) {
			v := secrets[name]
			if other, dup := seen[v]; dup && v != "" {
				add(name + " and " + other + " must be different")
			}
			seen[v] = name
		}

		// Printed OTPs and fake providers.
		switch c.SMSDriver {
		case "off", "msg91":
		case "console", "fake":
			add("SMS_DRIVER=" + c.SMSDriver + " does not send real messages (console prints OTPs to the log) and is not allowed in production; use off (codes go by Telegram)")
		default:
			add("SMS_DRIVER must be off or msg91 in production")
		}
		fakes := map[string]string{
			"PAYMENTS_PROVIDER": c.PaymentsProvider,
			"MAPS_PROVIDER":     c.MapsProvider,
			"MANDATES_PROVIDER": c.MandatesProvider,
			"PAYOUTS_PROVIDER":  c.PayoutsProvider,
		}
		for _, name := range sortedKeys(fakes) {
			if fakes[name] == "fake" || fakes[name] == "" {
				add(name + " must name a real provider in production (fake providers move no real money or data)")
			}
		}

		// The in-memory cache cannot be shared between processes and loses rate limits on restart.
		if c.CacheDriver != "redis" {
			add("CACHE_DRIVER must be redis (Valkey) in production; the in-memory cache is refused")
		}
		if !strings.HasPrefix(c.RedisURL, "redis://") && !strings.HasPrefix(c.RedisURL, "rediss://") {
			add("REDIS_URL must start with redis:// or rediss://")
		}

		// Plain-http addresses.
		if !strings.HasPrefix(c.PublicBaseURL, "https://") {
			add("PUBLIC_BASE_URL must use https in production")
		}
		if !strings.HasPrefix(c.MediaBaseURL, "https://") {
			add("MEDIA_BASE_URL must use https in production")
		}
		for _, o := range c.AllowedOrigins {
			if o == "*" || !strings.HasPrefix(o, "https://") {
				add("ALLOWED_ORIGINS must be explicit https origins in production (got " + o + ")")
			}
		}
		for _, app := range sortedKeys(c.WebAppOrigins) {
			for _, o := range strings.Split(c.WebAppOrigins[app], "|") {
				if o = strings.TrimRight(strings.TrimSpace(o), "/"); !strings.HasPrefix(o, "https://") || !slices.Contains(c.AllowedOrigins, o) {
					add("WEB_APP_ORIGINS: " + app + " must be https origins that are also in ALLOWED_ORIGINS (got " + o + ")")
				}
			}
		}

		// The development database password.
		if strings.Contains(c.DatabaseURL, "hyperlocall:hyperlocall@") {
			add("DATABASE_URL uses the development password")
		}
		if c.AdminBootstrapPassword != "" && len(c.AdminBootstrapPassword) < 14 {
			add("ADMIN_BOOTSTRAP_PASSWORD must be at least 14 characters")
		}
	}

	if len(problems) > 0 {
		return errors.New("invalid configuration:\n - " + strings.Join(problems, "\n - "))
	}
	return nil
}

// weakSecret reports whether a secret is too short or is one of the built-in development values.
func weakSecret(s string) bool {
	return len(s) < minSecretLength || strings.HasPrefix(s, devSecretPrefix)
}

// sortedKeys returns a map's keys in a fixed order, so error messages are stable.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// strEnv returns the environment variable, or def when it is empty.
func strEnv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// listEnv splits a comma-separated environment variable into a clean list.
func listEnv(key, def string) []string {
	var out []string
	for _, part := range strings.Split(strEnv(key, def), ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// pairsEnv reads "name=value,name=value" into a map (empty parts are skipped).
func pairsEnv(key, def string) map[string]string {
	out := map[string]string{}
	for _, part := range listEnv(key, def) {
		name, value, ok := strings.Cut(part, "=")
		name, value = strings.TrimSpace(name), strings.TrimRight(strings.TrimSpace(value), "/")
		if ok && name != "" && value != "" {
			out[name] = value
		}
	}
	return out
}

// boolEnv reads a true/false environment variable.
func boolEnv(key string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// intEnv reads a whole-number environment variable.
func intEnv(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be a whole number: %w", key, err)
	}
	return n, nil
}

// durationEnv reads a duration such as "15m" or "720h".
func durationEnv(key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration like 15m: %w", key, err)
	}
	return d, nil
}
