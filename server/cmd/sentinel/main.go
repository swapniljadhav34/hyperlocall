// Command sentinel is the zero-AI watchdog. It runs as its own process, next to the API, so it
// keeps watching even when the API itself has crashed.
//
// It checks the system at the interval set in the admin console, records incidents with a
// cleaned incident bundle, and sends SOS alerts (WhatsApp, then SMS; Telegram as an optional
// copy). It never calls an AI model and never changes the system: an owner may ask for one AI
// analysis of an incident from the console, and takes any action there.
//
// Settings that only the installer sets (environment variables):
//
//	DATABASE_URL                same database as the API
//	SETTINGS_ENCRYPTION_KEY     same key as the API (to read the platform settings' secrets)
//	SENTINEL_COMPOSE_FILE       docker compose file, used only to read the API's logs (optional)
//	SENTINEL_LOG_FILES          log files for the incident bundle, e.g. "api=/var/log/api.log"
//	REDIS_URL                   Valkey, watched and used for the SOS quiet time (optional)
//	SENTINEL_INCIDENT_DIR       folder for incident bundles when R2 or the database is down
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/redis/go-redis/v9"

	// aiops registers the internal.service_token setting that the synthetic journey reads.
	_ "hyperlocall/internal/aiops"
	"hyperlocall/internal/config"
	"hyperlocall/internal/db"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/sentinel"
	"hyperlocall/internal/settings"
)

// main loads settings, connects to the database and runs the harness until stopped.
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	if err := run(); err != nil {
		slog.Error("sentinel stopped", "err", err)
		os.Exit(1)
	}
}

// run does the real work of main, so errors can be returned normally.
func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.IsProduction() {
		if err := cfg.Validate(); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL, 5)
	if err != nil {
		return err
	}
	defer pool.Close()
	// The API normally applies migrations; doing it here too is safe (they are locked) and
	// lets the harness start first.
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	box, err := secretbox.New(cfg.SettingsEncryptionKey)
	if err != nil {
		slog.Warn("SETTINGS_ENCRYPTION_KEY missing or too short: a saved AI key cannot be read", "err", err)
		box = nil
	}

	compose := os.Getenv("SENTINEL_COMPOSE_FILE")
	svc := sentinel.NewService(&sentinel.Store{Pool: pool, Box: box},
		sentinel.Runbook{ComposeFile: compose, LogFiles: parseLogFiles(os.Getenv("SENTINEL_LOG_FILES"))})
	svc.Host, _ = os.Hostname()
	// The synthetic order journey signs in with the AI services token saved in the console settings.
	platform := &settings.Store{Pool: pool, Box: box, Production: cfg.IsProduction()}
	svc.ServiceToken = func() string { return platform.Secret("internal.service_token") }
	svc.Production = cfg.IsProduction()
	svc.Platform = platform
	svc.IncidentDir = os.Getenv("SENTINEL_INCIDENT_DIR")
	if os.Getenv("REDIS_URL") != "" {
		opts, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			return fmt.Errorf("REDIS_URL is not a valid Valkey address: %w", err)
		}
		svc.Valkey = redis.NewClient(opts)
		defer svc.Valkey.Close()
	}

	slog.Info("sentinel started", "compose_logs", compose != "")
	svc.Run(ctx)
	return nil
}

// parseLogFiles reads "name=path;name2=path2" into a map.
func parseLogFiles(spec string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(spec, ";") {
		name, path, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && name != "" && path != "" {
			out[strings.TrimSpace(name)] = strings.TrimSpace(path)
		}
	}
	return out
}
