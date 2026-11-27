// Command worker runs only HyperLocall's background jobs (no HTTP). At launch the api binary
// runs the jobs itself; this binary exists for the scale path, when jobs move to their own process.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"hyperlocall/internal/app"
	"hyperlocall/internal/config"
)

// main loads and validates the configuration, then runs background jobs until stopped.
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	cfg, err := config.Load()
	if err != nil {
		slog.Error("could not load configuration", "err", err)
		os.Exit(1)
	}
	if err := cfg.Validate(); err != nil {
		slog.Error("unsafe or invalid configuration", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg)
	if err != nil {
		slog.Error("could not start", "err", err)
		os.Exit(1)
	}
	defer a.Close()
	slog.Info("HyperLocall worker running", "env", cfg.AppEnv)
	_ = a.RunWorkerOnly(ctx)
}
