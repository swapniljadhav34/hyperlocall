// Package app builds the whole HyperLocall backend from its configuration: database, cache,
// settings, services, HTTP routes and background workers. cmd/api and cmd/worker both use it.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/coins"
	"hyperlocall/internal/config"
	"hyperlocall/internal/db"
	"hyperlocall/internal/delivery"
	"hyperlocall/internal/dispatch"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/idem"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/maps"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/payments"
	"hyperlocall/internal/pilots"
	"hyperlocall/internal/places"
	"hyperlocall/internal/platform"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/settle"
	"hyperlocall/internal/tax"
	"hyperlocall/internal/tracking"
	"hyperlocall/internal/users"
	"hyperlocall/internal/vault"
)

// App holds every long-lived part of the backend.
type App struct {
	// Config is the start-up configuration from the environment.
	Config *config.Config
	// Pool is the PostgreSQL connection pool.
	Pool *pgxpool.Pool
	// Cache is Valkey (production) or the in-memory cache (development and tests).
	Cache cache.Cache
	// Limiter counts requests for rate limits.
	Limiter *httpx.Limiter
	// SettingsBox seals provider keys saved from the console.
	SettingsBox *secretbox.Box
	// SensitiveBox seals KYC documents and prescriptions (a different key).
	SensitiveBox *secretbox.Box
	// Settings holds every business setting the owner manages in the console.
	Settings *settings.Store
	// Flags reads the on/off feature switches.
	Flags *flags.Flags
	// Worker runs background jobs.
	Worker *jobs.Worker
	// Tokens issues and checks sign-in tokens.
	Tokens *auth.Tokens
	// OTP sends and checks login codes.
	OTP *auth.OTPService
	// FakeSMS receives login codes when the SMS driver is "fake" (tests and staging only).
	FakeSMS *auth.FakeSMS
	// Auth serves sign-in for every app.
	Auth *auth.Service
	// Users serves the person's own account.
	Users *users.Service
	// Vault keeps identity and health documents.
	Vault *vault.Vault
	// Partners serves businesses, stores, staff, licences and KYC.
	Partners *partners.Service
	// Pilots serves pilot sign-up, documents, shifts and the pro tier.
	Pilots *pilots.Service
	// Places serves cities and zones.
	Places *places.Service
	// Catalog is the cached services and categories with the switchboard and visibility rule.
	Catalog *services.Catalog
	// Maps answers paid map questions within daily budgets.
	Maps *maps.Service
	// Pricing is the published, versioned pricing configuration.
	Pricing *pricecfg.Store
	// Orders is the goods-order logic (quote, place, lifecycle, cancellations, returns, reviews).
	Orders *orders.Service
	// Payments takes money through the providers of 5.16 with trusted confirmations only.
	Payments *payments.Service
	// Settle posts delivered orders, refunds and payouts to the ledger and issues invoices.
	Settle *settle.Service
	// Payouts pays refunds and pilots from the platform's bank, with four-eyes approval.
	Payouts *settle.Payouts
	// Tracking holds live pilot locations and order trails (never in PostgreSQL).
	Tracking tracking.Store
	// Hub is the realtime WebSocket hub (GET /v1/stream).
	Hub *realtime.Hub
	// Dispatch chooses pilots and sends offers.
	Dispatch *dispatch.Service
	// Delivery serves the pilot's side of orders, safety, cash, SOS, tracking and calls.
	Delivery *delivery.Service
	// Handler is the complete HTTP handler with all middleware.
	Handler http.Handler

	// periodic lists the jobs the scheduler enqueues on a fixed interval.
	periodic []jobs.Periodic
	// background holds functions that run until the app shuts down (workers, tickers).
	background []func(ctx context.Context)
	// closers are called on shutdown, in reverse order.
	closers []func()
}

// defaultFlags are the feature switches every install starts with.
var defaultFlags = []flags.Default{
	{Key: "gift_cards", Enabled: false, Description: "Gift cards. Off until the lawyer clears them under RBI prepaid-instrument rules. (Lawyer)"},
	{Key: "surge_pricing", Enabled: false, Description: "Surge charges. When on, customers see a clear notice before paying."},
	{Key: "whatsapp_orders", Enabled: false, Description: "Ordering by WhatsApp for phone-only customers."},
	{Key: "ios_live_activity", Enabled: false, Description: "Live order status on the iPhone lock screen."},
}

// New connects to the database and cache and builds every service.
func New(ctx context.Context, cfg *config.Config) (*App, error) {
	a := &App{Config: cfg}
	if err := a.build(ctx); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

// build does the work of New; on error, New releases whatever was opened.
func (a *App) build(ctx context.Context) error {
	cfg := a.Config
	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return err
	}
	a.Pool = pool
	a.closers = append(a.closers, pool.Close)

	if cfg.RunMigrations {
		if err := db.Migrate(ctx, pool); err != nil {
			return err
		}
	}

	switch cfg.CacheDriver {
	case "redis":
		r, err := cache.NewRedis(ctx, cfg.RedisURL)
		if err != nil {
			return fmt.Errorf("connect to Valkey/Redis: %w", err)
		}
		a.Cache = r
	default:
		m := cache.NewMemory()
		a.Cache = m
		a.closers = append(a.closers, m.Close)
	}
	a.Limiter = &httpx.Limiter{Cache: a.Cache, TrustProxy: cfg.TrustProxyHeaders}

	if a.SettingsBox, err = secretbox.NewWithOld(cfg.SettingsEncryptionKey, cfg.SettingsEncryptionKeyOld); err != nil {
		return fmt.Errorf("SETTINGS_ENCRYPTION_KEY: %w", err)
	}
	if a.SensitiveBox, err = secretbox.New(cfg.SensitiveEncryptionKey); err != nil {
		return fmt.Errorf("SENSITIVE_ENCRYPTION_KEY: %w", err)
	}
	a.Settings = &settings.Store{Pool: pool, Box: a.SettingsBox, Production: cfg.IsProduction(), Seeds: seedsFrom(cfg)}

	// A live server must not run with any test-only setting saved in the console (for example a
	// fake payment provider), even if the environment itself is clean.
	if cfg.IsProduction() {
		if problems := a.Settings.ProductionProblems(); len(problems) > 0 {
			return errors.New("unsafe settings for a live server:\n - " + strings.Join(problems, "\n - "))
		}
	}

	if err := flags.EnsureDefaults(ctx, pool, defaultFlags); err != nil {
		return fmt.Errorf("feature switches: %w", err)
	}
	a.Flags = &flags.Flags{Pool: pool}

	// Sign-in: tokens, codes, and the services that use them.
	a.Tokens = auth.NewTokens(pool, cfg.JWTSecret, a.Cache, a.Settings, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	a.FakeSMS = &auth.FakeSMS{}
	a.OTP = auth.NewOTPService(pool, cfg.OTPSecret, auth.LiveSMS{Settings: a.Settings, Fake: a.FakeSMS}, a.Limiter, a.Settings)
	a.Auth = &auth.Service{Pool: pool, Tokens: a.Tokens, OTP: a.OTP, Cache: a.Cache, Limiter: a.Limiter, Settings: a.Settings,
		Box: a.SettingsBox, TrustProxy: cfg.TrustProxyHeaders, SecureCookies: cfg.IsProduction(), WebOrigins: cfg.WebAppOrigins,
		Resolvers: auth.DefaultResolvers()}
	a.Auth.Resolvers[auth.KindPartner] = partners.Resolver{}
	a.Auth.Resolvers[auth.KindPilot] = pilots.Resolver{}
	if err := auth.BootstrapAdmin(ctx, pool, cfg.AdminBootstrapEmail, cfg.AdminBootstrapPassword); err != nil {
		return err
	}
	a.Users = &users.Service{Pool: pool, Tokens: a.Tokens, OTP: a.OTP, Limiter: a.Limiter, Settings: a.Settings, TrustProxy: cfg.TrustProxyHeaders}
	a.Vault = &vault.Vault{Box: a.SensitiveBox}
	a.Partners = &partners.Service{Pool: pool, Tokens: a.Tokens, OTP: a.OTP, Settings: a.Settings, Vault: a.Vault, Box: a.SensitiveBox, TrustProxy: cfg.TrustProxyHeaders}
	a.Pilots = &pilots.Service{Pool: pool, Tokens: a.Tokens, OTP: a.OTP, Settings: a.Settings, Vault: a.Vault, Box: a.SensitiveBox, TrustProxy: cfg.TrustProxyHeaders}
	a.Places = &places.Service{Pool: pool, Tokens: a.Tokens, TrustProxy: cfg.TrustProxyHeaders}
	a.Catalog = &services.Catalog{Pool: pool}
	a.Maps = &maps.Service{Pool: pool, Cache: a.Cache, Settings: a.Settings}
	if a.Pricing, err = pricecfg.NewStore(ctx, pool); err != nil {
		return fmt.Errorf("pricing configuration: %w", err)
	}
	a.Orders = &orders.Service{Pool: pool, Settings: a.Settings, Pricing: a.Pricing, Catalog: a.Catalog, Box: a.SettingsBox, TrustProxy: cfg.TrustProxyHeaders}
	a.Settle = &settle.Service{Pool: pool, Settings: a.Settings}
	a.Orders.OnDelivered = func(ctx context.Context, tx pgx.Tx, orderID string) error {
		if err := a.Settle.Delivered(ctx, tx, orderID); err != nil {
			return err
		}
		if err := dispatch.Delivered(ctx, tx, orderID); err != nil {
			return err
		}
		return a.Settle.IssueForOrder(ctx, tx, orderID)
	}
	a.Payments = &payments.Service{Pool: pool, Settings: a.Settings, Orders: a.Orders, Box: a.SensitiveBox, Gateway: payments.FakeGateway{}, TrustProxy: cfg.TrustProxyHeaders}
	a.Payouts = &settle.Payouts{Pool: pool, Settings: a.Settings, Box: a.SensitiveBox, RefundGateway: payments.FakeGateway{}, TrustProxy: cfg.TrustProxyHeaders, Invoices: a.Settle}

	// Delivery: live locations (Valkey in production), the realtime hub, dispatch and the pilot's side.
	var rdb *redis.Client
	if r, ok := a.Cache.(*cache.Redis); ok {
		rdb = r.Client()
		a.Tracking = tracking.NewRedis(rdb)
	} else {
		a.Tracking = tracking.NewMemory()
	}
	a.Dispatch = &dispatch.Service{Pool: pool, Settings: a.Settings, Pricing: a.Pricing, Tracking: a.Tracking}
	a.Delivery = &delivery.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, Orders: a.Orders, Dispatch: a.Dispatch, Tracking: a.Tracking,
		Cache: a.Cache, Limiter: a.Limiter, Maps: a.Maps, Pricing: a.Pricing, TrustProxy: cfg.TrustProxyHeaders}
	a.Hub = realtime.NewHub(a.Tokens, a.Delivery.Authorize, originHosts(cfg.AllowedOrigins), rdb)
	a.Hub.SetLocationHandler(a.Delivery.LocationHandler)
	a.Dispatch.RT, a.Delivery.RT = a.Hub, a.Hub
	a.Pilots.OnStatus = a.Delivery.OnPilotStatus
	if rdb != nil {
		a.background = append(a.background, a.Hub.RunRedis)
	}

	a.Worker = jobs.NewWorker(pool, cfg.WorkerConcurrency)
	a.registerHousekeeping()
	a.Dispatch.RegisterJobs(a.Worker)
	a.Worker.Handle("housekeeping.pilot_flags", func(ctx context.Context, _ json.RawMessage) error {
		// DPDP retention: location warnings older than the retention period are deleted. (Lawyer)
		_, err := a.Pool.Exec(ctx, `DELETE FROM pilot_location_flags WHERE created_at < now() - make_interval(days => $1::int)`,
			a.Settings.Int("pilots.location_flags_retention_days"))
		return err
	})
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "housekeeping.pilot_flags", Every: 24 * time.Hour})
	a.periodic = append(a.periodic, (&orders.HTTP{Orders: a.Orders, Tokens: a.Tokens}).RegisterJobs(a.Worker)...)
	a.Worker.Handle("money.refunds", func(ctx context.Context, _ json.RawMessage) error { _, err := a.Payouts.MakeRefunds(ctx); return err })
	a.Worker.Handle("money.settle_due", func(ctx context.Context, _ json.RawMessage) error { _, err := a.Settle.SettleDue(ctx); return err })
	a.Worker.Handle("money.mandates", func(ctx context.Context, _ json.RawMessage) error { return a.Settle.RunMandates(ctx) })
	a.Worker.Handle("money.integrity", func(ctx context.Context, _ json.RawMessage) error {
		problems, err := a.Settle.CheckIntegrity(ctx)
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			slog.Error("MONEY INTEGRITY CHECK FAILED", "problems", problems)
		}
		return nil
	})
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "money.refunds", Every: 5 * time.Minute},
		jobs.Periodic{Kind: "money.settle_due", Every: time.Hour}, jobs.Periodic{Kind: "money.mandates", Every: time.Hour},
		jobs.Periodic{Kind: "money.integrity", Every: 24 * time.Hour})

	a.Handler = a.routes()
	return nil
}

// originHosts turns allowed web origins ("https://shop.hyperlocall.in") into the host patterns the
// WebSocket checks a browser's Origin against. Phone apps send no Origin and are not affected.
func originHosts(origins []string) []string {
	var out []string
	for _, o := range origins {
		if u, err := url.Parse(o); err == nil && u.Host != "" {
			out = append(out, u.Host)
		}
	}
	return out
}

// seedsFrom maps the provider choices in the environment to the console settings they seed.
func seedsFrom(cfg *config.Config) map[string]string {
	return map[string]string{
		"sms.driver":        cfg.SMSDriver,
		"payments.provider": cfg.PaymentsProvider,
		"maps.provider":     cfg.MapsProvider,
		"mandates.provider": cfg.MandatesProvider,
		"payouts.provider":  cfg.PayoutsProvider,
	}
}

// registerHousekeeping adds the platform's own clean-up jobs.
func (a *App) registerHousekeeping() {
	a.Worker.Handle("housekeeping.idempotency", func(ctx context.Context, _ json.RawMessage) error {
		days := a.Settings.Int("jobs.keep_idempotency_days")
		n, err := idem.DeleteOlderThan(ctx, a.Pool, time.Duration(days)*24*time.Hour)
		if err == nil && n > 0 {
			slog.Info("housekeeping: removed old idempotency records", "count", n)
		}
		return err
	})
	a.Worker.Handle("housekeeping.purge_closed_accounts", func(ctx context.Context, _ json.RawMessage) error {
		n, err := users.PurgeDue(ctx, a.Pool)
		if n > 0 {
			slog.Info("housekeeping: erased personal data of closed accounts", "count", n)
		}
		return err
	})
	a.Worker.Handle("housekeeping.login_records", func(ctx context.Context, _ json.RawMessage) error {
		// Login codes older than a day, and refresh tokens that were used or expired a week ago,
		// can never be used again.
		if _, err := a.Pool.Exec(ctx, `DELETE FROM otp_codes WHERE created_at < now() - interval '1 day'`); err != nil {
			return err
		}
		_, err := a.Pool.Exec(ctx, `DELETE FROM refresh_tokens WHERE (used_at IS NOT NULL AND used_at < now() - interval '7 days')
			OR expires_at < now() - interval '7 days'`)
		return err
	})
	a.Worker.Handle("housekeeping.expire_documents", func(ctx context.Context, _ json.RawMessage) error {
		n, err := partners.ExpireDocuments(ctx, a.Pool, a.Settings.Int("kyc.licence_reminder_days"))
		if n > 0 {
			slog.Info("housekeeping: licences expired", "count", n)
		}
		return err
	})
	a.Worker.Handle("stock.release_expired_holds", func(ctx context.Context, _ json.RawMessage) error {
		_, err := inventory.ReleaseExpired(ctx, a.Pool)
		return err
	})
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "stock.release_expired_holds", Every: time.Minute})
	a.Worker.Handle("coins.expire", func(ctx context.Context, _ json.RawMessage) error {
		n, err := coins.Expire(ctx, a.Pool, time.Now())
		if n > 0 {
			slog.Info("coins expired", "earns", n)
		}
		return err
	})
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "coins.expire", Every: 24 * time.Hour})
	a.Worker.Handle("housekeeping.maps_cache", func(ctx context.Context, _ json.RawMessage) error { return a.Maps.Sweep(ctx) })
	a.periodic = append(a.periodic,
		jobs.Periodic{Kind: "housekeeping.maps_cache", Every: 24 * time.Hour},
		jobs.Periodic{Kind: "housekeeping.expire_documents", Every: 24 * time.Hour},
		jobs.Periodic{Kind: "housekeeping.idempotency", Every: 24 * time.Hour},
		jobs.Periodic{Kind: "housekeeping.purge_closed_accounts", Every: 24 * time.Hour},
		jobs.Periodic{Kind: "housekeeping.login_records", Every: 6 * time.Hour},
	)
}

// routes builds the HTTP router with all middleware.
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()

	// Liveness: the process is running. Readiness: the database answers too.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.Pool.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	a.Auth.Routes(mux)
	a.Users.Routes(mux)
	a.Partners.Routes(mux)
	a.Pilots.Routes(mux)
	a.Places.Routes(mux)
	(&services.HTTP{Catalog: a.Catalog, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&maps.HTTP{Maps: a.Maps, Tokens: a.Tokens, Limiter: a.Limiter}).Routes(mux)
	(&catalog.Service{Pool: a.Pool, Tokens: a.Tokens, Catalog: a.Catalog, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&inventory.Service{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&pricecfg.Admin{Store: a.Pricing, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux, a.Tokens)
	(&tax.Admin{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&coins.HTTP{Pool: a.Pool, Tokens: a.Tokens}).Routes(mux)
	(&promo.Admin{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&orders.HTTP{Orders: a.Orders, Tokens: a.Tokens}).Routes(mux)
	a.Payments.Routes(mux, a.Tokens)
	a.Payouts.Routes(mux, a.Tokens)
	a.Settle.InvoiceRoutes(mux, a.Tokens)
	a.Settle.MandateRoutes(mux, a.Tokens)
	(&platform.Admin{Pool: a.Pool, Tokens: a.Tokens, Settings: a.Settings, Flags: a.Flags, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	a.Delivery.Routes(mux)
	mux.Handle("GET /v1/stream", a.Hub)

	// Anything not matched gets a JSON 404 (instead of Go's plain-text page).
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			httpx.WriteError(w, r, httpx.NotFound("No such endpoint."))
			return
		}
		// Let the mux serve the request itself: only ServeHTTP fills in path values like {id}.
		mux.ServeHTTP(w, r)
	})

	return httpx.Chain(root,
		httpx.RequestLogger(),
		httpx.Recover(),
		httpx.SecurityHeaders(a.Config.IsProduction()),
		httpx.CORS(a.Config.AllowedOrigins),
		httpx.CSRFGuard(a.Config.AllowedOrigins),
		// General flood protection per IP; sensitive routes have tighter limits of their own.
		a.Limiter.PerIPFunc("all", func() int { return int(a.Settings.Int("security.requests_per_minute_per_ip")) }, time.Minute),
	)
}

// Run serves HTTP (and, when enabled, background jobs) until ctx is cancelled, then shuts down cleanly.
func (a *App) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              a.Config.HTTPAddr,
		Handler:           a.Handler,
		ReadHeaderTimeout: 10 * time.Second, // protects against slow-header (Slowloris) attacks
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// No WriteTimeout: WebSocket connections stay open for a long time.
	}

	workerCtx, stopWorkers := context.WithCancel(ctx)
	defer stopWorkers()
	done := make(chan struct{})
	if a.Config.RunWorkers {
		done = a.StartBackground(workerCtx)
	} else {
		close(done)
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("HyperLocall API listening", "addr", a.Config.HTTPAddr, "env", a.Config.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errCh:
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	stopWorkers()
	select {
	case <-done:
	case <-shutdownCtx.Done():
	}
	return runErr
}

// RunWorkerOnly runs background jobs without serving HTTP (cmd/worker), until ctx is cancelled.
func (a *App) RunWorkerOnly(ctx context.Context) error {
	<-a.StartBackground(ctx)
	return nil
}

// StartBackground starts the job worker, the scheduler and any other background loops. The
// returned channel is closed after all of them stop (after ctx is cancelled).
func (a *App) StartBackground(ctx context.Context) chan struct{} {
	loops := append([]func(context.Context){
		a.Worker.Run,
		func(ctx context.Context) { jobs.RunScheduler(ctx, a.Pool, a.periodic) },
	}, a.background...)
	done := make(chan struct{})
	finished := make(chan struct{}, len(loops))
	for _, run := range loops {
		go func(run func(context.Context)) {
			defer func() { finished <- struct{}{} }()
			run(ctx)
		}(run)
	}
	go func() {
		for range loops {
			<-finished
		}
		close(done)
	}()
	return done
}

// Close releases database and cache connections, in reverse order of opening.
func (a *App) Close() {
	for i := len(a.closers) - 1; i >= 0; i-- {
		a.closers[i]()
	}
	a.closers = nil
}
