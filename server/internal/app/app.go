// Package app builds the whole HyperLocall backend from its configuration: database, cache,
// settings, services, HTTP routes and background workers. cmd/api and cmd/worker both use it.
package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"hyperlocall/internal/ads"
	"hyperlocall/internal/aiops"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/bookings"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/catalog"
	"hyperlocall/internal/coins"
	"hyperlocall/internal/config"
	"hyperlocall/internal/db"
	"hyperlocall/internal/delivery"
	"hyperlocall/internal/dispatch"
	"hyperlocall/internal/experience"
	"hyperlocall/internal/extras"
	"hyperlocall/internal/flags"
	"hyperlocall/internal/health"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/idem"
	"hyperlocall/internal/integrations"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/listing"
	"hyperlocall/internal/lists"
	"hyperlocall/internal/logistics"
	"hyperlocall/internal/maps"
	"hyperlocall/internal/mascot"
	"hyperlocall/internal/media"
	"hyperlocall/internal/merch"
	"hyperlocall/internal/mlexport"
	"hyperlocall/internal/money"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/ops"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/partnerapp"
	"hyperlocall/internal/partners"
	"hyperlocall/internal/payments"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/pilots"
	"hyperlocall/internal/places"
	"hyperlocall/internal/platform"
	"hyperlocall/internal/pricecfg"
	"hyperlocall/internal/printing"
	"hyperlocall/internal/promo"
	"hyperlocall/internal/realtime"
	"hyperlocall/internal/routing"
	"hyperlocall/internal/secretbox"
	"hyperlocall/internal/sentinel"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/settle"
	"hyperlocall/internal/signals"
	"hyperlocall/internal/storerefunds"
	"hyperlocall/internal/studio"
	"hyperlocall/internal/subscriptions"
	"hyperlocall/internal/support"
	"hyperlocall/internal/switchboard"
	"hyperlocall/internal/tax"
	"hyperlocall/internal/telegram"
	"hyperlocall/internal/tokens"
	"hyperlocall/internal/tracking"
	"hyperlocall/internal/updates"
	"hyperlocall/internal/users"
	"hyperlocall/internal/vault"
)

// App holds every long-lived part of the backend.
type App struct {
	// PartnerApp serves the partner app's Today, stock confirm, insights and festival screens.
	PartnerApp *partnerapp.Service
	// Lists is the saved-list query engine (G3).
	Lists *lists.Service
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
	// Telegram is the HyperLocall bot: login codes and notifications.
	Telegram *telegram.Bot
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
	// Refunds records refunds a store owes a customer directly (direct pay, step 4).
	Refunds *storerefunds.Service
	// Tracking holds live pilot locations and order trails (never in PostgreSQL).
	Tracking tracking.Store
	// Hub is the realtime WebSocket hub (GET /v1/stream).
	Hub *realtime.Hub
	// Dispatch chooses pilots and sends offers.
	Dispatch *dispatch.Service
	// Delivery serves the pilot's side of orders, safety, cash, SOS, tracking and calls.
	Delivery *delivery.Service
	// Bookings serves home services: job menus, slots, professionals, extras and guarantees.
	Bookings *bookings.Service
	// Health keeps prescriptions (their own schema, key and access log).
	Health *health.Service
	// MLExport writes PII-scrubbed data for offline model training.
	MLExport *mlexport.Service
	// Logistics serves parcels and transport, and scrap pickups.
	Logistics *logistics.Service
	// Printing serves print files and print jobs (go-live step 7).
	Printing *printing.Service
	// Subscriptions serves morning deliveries and builds each day's orders.
	Subscriptions *subscriptions.Service
	// Media keeps uploaded pictures, animations, models and videos.
	Media *media.Service
	// Updates is the own over-the-air update server for the phone apps.
	Updates *updates.Service
	// Notify stores and delivers notifications.
	Notify *notify.Engine
	// Support serves tickets, grievances and in-order chat.
	Support *support.Service
	// Experience serves the app start call and the admin's texts.
	Experience *experience.Service
	// Shop is the customer's product, store, category and search views (package catalog).
	Shop *catalog.Service
	// Listing keeps the listing facts (effective prices, discounts, sales) fresh for sorting.
	Listing *listing.Refresher
	// Merch serves tags, heroes, page sections, campaigns, brand accounts and measurement.
	Merch *merch.Service
	// Studio is the SDUI engine: docs, publishing, compiled screens, hydration and slots.
	Studio *studio.Service
	// Mascot is the mascot library (GET /v1/mascot and its admin).
	Mascot *mascot.Service
	// Signals keeps private behaviour signals for smart lists.
	Signals *signals.Service
	// Extras serves search suggestions, alerts, reviews, share links, the waitlist, referrals and app links.
	Extras *extras.Service
	// Ads sells and serves paid placements.
	Ads *ads.Service
	// FakeOutbox records push, WhatsApp and SMS messages when the SMS driver is "fake" (tests).
	FakeOutbox *notify.FakeOutbox
	// Roads is the OSRM road engine (with the free estimate as fallback).
	Roads *routing.Client
	// Batch is the VROOM batching optimiser on top of rule dispatch.
	Batch *dispatch.Batch
	// AIOps serves forecasts, suggested purchase orders, the solver log and photo-to-3D jobs.
	AIOps *aiops.Service
	// Ops handles owner alerts and app crash reports (step 13).
	Ops *ops.Service
	// AIAdmin serves the AI engineer's console screens (Sentinel itself runs as its own program).
	AIAdmin *sentinel.Admin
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
	{Key: "maintenance_mode", Enabled: false, Description: "Maintenance: no new orders, bookings, parcels or pickups. Orders already placed carry on."},
}

// newWorkRoutes are the requests that start new work; maintenance mode refuses them.
var newWorkRoutes = map[string]bool{
	"POST /v1/orders": true, "POST /v1/cart/quote": true, "POST /v1/bookings": true, "POST /v1/bookings/quote": true,
	"POST /v1/parcels": true, "POST /v1/parcels/quote": true, "POST /v1/scrap/pickups": true,
}

// maintenance refuses new orders, bookings, parcels and pickups while the maintenance_mode switch is
// on (Sentinel's safe control, 5.20 step 6). Everything else keeps working, so orders already placed
// are delivered and paid as usual.
func (a *App) maintenance(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if newWorkRoutes[r.Method+" "+r.URL.Path] && a.Flags.Enabled(r.Context(), platform.MaintenanceFlag) {
			msg := a.Settings.Text(platform.MaintenanceMessageKey)
			if msg == "" {
				msg = platform.DefaultMaintenanceMessage
			}
			e := &httpx.Error{Status: http.StatusServiceUnavailable, Code: "maintenance", Message: msg}
			if until := a.Settings.Text(platform.MaintenanceUntilKey); until != "" {
				e.Details = map[string]any{"until": until}
			}
			httpx.WriteError(w, r, e)
			return
		}
		next.ServeHTTP(w, r)
	})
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
	healthBox, err := secretbox.New(cfg.HealthEncryptionKey)
	if err != nil {
		return fmt.Errorf("HEALTH_ENCRYPTION_KEY: %w", err)
	}
	seeds, err := seedsFrom(cfg)
	if err != nil {
		return err
	}
	a.Settings = &settings.Store{Pool: pool, Box: a.SettingsBox, Production: cfg.IsProduction(), Seeds: seeds}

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
	a.Health = &health.Service{Pool: pool, Box: healthBox, Tokens: a.Tokens, Settings: a.Settings, TrustProxy: cfg.TrustProxyHeaders}
	a.FakeSMS = &auth.FakeSMS{}
	a.OTP = auth.NewOTPService(pool, cfg.OTPSecret, auth.LiveSMS{Settings: a.Settings, Fake: a.FakeSMS}, a.Limiter, a.Settings)
	a.OTP.WhatsApp = &auth.WhatsAppOTP{Settings: a.Settings, Fake: a.FakeSMS} // optional (setting login.otp_channel)
	// Telegram carries every login code and notification (owner decision, Dec 2026: no SMS).
	a.Telegram = &telegram.Bot{Pool: pool, Settings: a.Settings, Cache: a.Cache, PublicBaseURL: cfg.PublicBaseURL, Fake: a.FakeSMS}
	a.OTP.Telegram = a.Telegram
	a.Telegram.OnLinked = a.OTP.SendLinked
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
	a.Pilots.Catalog = a.Catalog
	a.Roads = &routing.Client{Settings: a.Settings}
	a.Maps = &maps.Service{Pool: pool, Cache: a.Cache, Settings: a.Settings, Roads: a.Roads}
	if a.Pricing, err = pricecfg.NewStore(ctx, pool); err != nil {
		return fmt.Errorf("pricing configuration: %w", err)
	}
	a.Orders = &orders.Service{Pool: pool, Settings: a.Settings, Pricing: a.Pricing, Catalog: a.Catalog, Box: a.SettingsBox, TrustProxy: cfg.TrustProxyHeaders, Roads: a.Roads}
	// Notifications: the inbox and live connection first; push, WhatsApp and SMS when switched on.
	a.Notify = &notify.Engine{Pool: pool, Settings: a.Settings, Telegram: a.Telegram, ServiceShown: a.Catalog.ShownToUser}
	if cfg.SMSDriver == "fake" && !cfg.IsProduction() {
		a.FakeOutbox = &notify.FakeOutbox{}
		a.Notify.Fake = a.FakeOutbox
	}
	a.Orders.Notify = a.Notify
	a.Settle = &settle.Service{Pool: pool, Settings: a.Settings, Pricing: a.Pricing}
	a.Orders.OnDelivered = func(ctx context.Context, tx pgx.Tx, orderID string) error {
		if err := a.Settle.Delivered(ctx, tx, orderID); err != nil {
			return fmt.Errorf("settle: %w", err)
		}
		if err := dispatch.Delivered(ctx, tx, orderID); err != nil {
			return fmt.Errorf("pilot pay: %w", err)
		}
		if err := a.Settle.IssueForOrder(ctx, tx, orderID); err != nil {
			return fmt.Errorf("invoices: %w", err)
		}
		return nil
	}
	// A returned item that pays for a new size gets a credit note instead of a refund.
	a.Orders.CreditNote = a.Settle.CreditNote
	// The card gateway follows the payments mode: pretend money in the fake mode, Razorpay when live.
	cardGateway := payments.SettingsGateway{Settings: a.Settings}
	zohoGateway := payments.ZohoGateway{Settings: a.Settings}
	a.Orders.ZohoReady = zohoGateway.Ready
	a.Payments = &payments.Service{Pool: pool, Settings: a.Settings, Orders: a.Orders, Box: a.SensitiveBox, Gateway: cardGateway, Zoho: zohoGateway, TrustProxy: cfg.TrustProxyHeaders, Limiter: a.Limiter,
		Invoices: a.Settle, PublicBaseURL: cfg.PublicBaseURL, LinkKey: deriveKey(cfg.JWTSecret, "razorpay-checkout-link"), Notify: a.Notify}
	a.Payouts = &settle.Payouts{Pool: pool, Settings: a.Settings, Box: a.SensitiveBox, RefundGateway: cardGateway, ZohoRefunds: zohoGateway, TrustProxy: cfg.TrustProxyHeaders, Invoices: a.Settle}
	// With direct pay the store refunds the customer itself (UPI with UTR, cash code, replacement or
	// voucher); HyperLocall only gives back its own share of returned items.
	a.Refunds = &storerefunds.Service{Pool: pool, Settings: a.Settings, Box: a.SettingsBox, Tokens: a.Tokens, TrustProxy: cfg.TrustProxyHeaders,
		OnReturnSettled: a.Settle.RestoreReturnCommission}
	a.Orders.Refunds, a.Payouts.StoreRefunds = a.Refunds, a.Refunds
	a.Orders.ReturnReversal, a.Orders.RestoreCommission = a.Settle.ReturnReversal, a.Settle.RestoreReturnCommission

	// Delivery: live locations (Valkey in production), the realtime hub, dispatch and the pilot's side.
	var rdb *redis.Client
	if r, ok := a.Cache.(*cache.Redis); ok {
		rdb = r.Client()
		a.Tracking = tracking.NewRedis(rdb)
	} else {
		a.Tracking = tracking.NewMemory()
	}
	a.Dispatch = &dispatch.Service{Pool: pool, Settings: a.Settings, Pricing: a.Pricing, Tracking: a.Tracking}
	// Bookings, parcels, scrap pickups and subscriptions are orders of other kinds (step 10).
	a.Bookings = &bookings.Service{Pool: pool, Settings: a.Settings, Orders: a.Orders, Pricing: a.Pricing, Catalog: a.Catalog, Health: a.Health,
		Vault: a.Vault, Tokens: a.Tokens, TrustProxy: cfg.TrustProxyHeaders}
	a.Logistics = &logistics.Service{Pool: pool, Settings: a.Settings, Orders: a.Orders, Pricing: a.Pricing, Catalog: a.Catalog, Tokens: a.Tokens,
		Box: a.SensitiveBox, TrustProxy: cfg.TrustProxyHeaders}
	a.Subscriptions = &subscriptions.Service{Pool: pool, Settings: a.Settings, Orders: a.Orders, Tokens: a.Tokens, TrustProxy: cfg.TrustProxyHeaders}
	a.Delivery = &delivery.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, Orders: a.Orders, Dispatch: a.Dispatch, Logistics: a.Logistics, Roads: a.Roads,
		Tracking: a.Tracking, Cache: a.Cache, Limiter: a.Limiter, Maps: a.Maps, Pricing: a.Pricing, TrustProxy: cfg.TrustProxyHeaders}
	a.Hub = realtime.NewHub(a.Tokens, a.Delivery.Authorize, originHosts(cfg.AllowedOrigins), rdb)
	a.Hub.SetLocationHandler(a.Delivery.LocationHandler)
	a.Dispatch.RT, a.Delivery.RT = a.Hub, a.Hub
	a.Bookings.RT, a.Logistics.RT, a.Subscriptions.RT, a.Notify.RT = a.Hub, a.Hub, a.Hub, a.Hub
	a.Bookings.Notify, a.Subscriptions.Notify, a.Delivery.Notify = a.Notify, a.Notify, a.Notify
	a.Dispatch.AfterStatus, a.Dispatch.OnOffer = a.Notify.OnOrderStatus, a.Notify.Offer
	a.Hub.SetAckHandler(a.Notify.Ack)

	// Look and content (step 11).
	a.Media = &media.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, Limiter: a.Limiter, LocalDir: cfg.MediaDir, BaseURL: cfg.MediaBaseURL}
	a.Updates = &updates.Service{Pool: pool, Tokens: a.Tokens, Settings: a.Settings, // files are kept in Postgres (media keys are pictures only)
		TrustProxy: cfg.TrustProxyHeaders, PublicBaseURL: cfg.PublicBaseURL}
	a.Refunds.Notify, a.Refunds.Media = a.Notify, a.Media
	a.Bookings.Media, a.Logistics.Media = a.Media, a.Media
	a.Orders.ReadPhoto = func(ctx context.Context, id string) ([]byte, string, error) { return a.Media.Read(ctx, pool, id) }
	a.Refunds.PIIBox = a.SensitiveBox
	a.Printing = &printing.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, Limiter: a.Limiter, Media: a.Media}
	a.Support = &support.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, Notify: a.Notify, RT: a.Hub, Limiter: a.Limiter, TrustProxy: cfg.TrustProxyHeaders}
	a.Experience = &experience.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, Catalog: a.Catalog, Media: a.Media,
		Flags: a.Flags, Support: a.Support, Cache: a.Cache, TrustProxy: cfg.TrustProxyHeaders}

	// Merchandising: listing facts, tags, heroes, pages, campaigns, brands and ads.
	a.Shop = &catalog.Service{Pool: pool, Tokens: a.Tokens, Catalog: a.Catalog, TrustProxy: cfg.TrustProxyHeaders, Media: a.Media, Settings: a.Settings}
	a.Merch = &merch.Service{Pool: pool, Tokens: a.Tokens, Settings: a.Settings, Catalog: a.Catalog, Shop: a.Shop, Media: a.Media, Notify: a.Notify,
		Cache: a.Cache, TrustProxy: cfg.TrustProxyHeaders, DeviceKey: deriveKey(cfg.JWTSecret, "merch-device-hash"), OnChange: a.Experience.Changed}
	a.Ads = &ads.Service{Pool: pool, Tokens: a.Tokens, Settings: a.Settings, Catalog: a.Catalog, Shop: a.Shop,
		Key: deriveKey(cfg.JWTSecret, "ad-token"), TrustProxy: cfg.TrustProxyHeaders}
	a.Listing = &listing.Refresher{Pool: pool, Settings: a.Settings, Changed: a.Merch.StoresChanged}
	a.Shop.Sponsor, a.Shop.TagSearched = a.Ads.Sponsor, a.Merch.TagSearched
	a.Merch.AdEvent = a.Ads.AdEvent
	a.Studio = &studio.Service{Pool: pool, Tokens: a.Tokens, Catalog: a.Catalog, Shop: a.Shop, Merch: a.Merch, Media: a.Media, Cache: a.Cache, Settings: a.Settings, Pricing: a.Pricing,
		Limiter: a.Limiter, TrustProxy: cfg.TrustProxyHeaders, Sponsor: a.Ads.Sponsor, Boosted: a.Ads.BoostedStores, Basket: a.Ads.BasketSuggestion}
	a.Mascot = &mascot.Service{Pool: pool, Tokens: a.Tokens, Media: a.Media, TrustProxy: cfg.TrustProxyHeaders}
	a.Orders.AfterPlace, a.Orders.AfterCancel = a.Merch.AfterPlace, a.Merch.AfterCancel
	a.Signals = &signals.Service{Pool: pool, Tokens: a.Tokens, Settings: a.Settings, Cache: a.Cache, Hash: a.Merch.HashID, CallerID: a.Shop.CallerID}

	// AI for operations (step 12).
	a.Batch = &dispatch.Batch{Dispatch: a.Dispatch, Routing: a.Roads}
	a.AIOps = &aiops.Service{Pool: pool, Settings: a.Settings, Tokens: a.Tokens, TrustProxy: cfg.TrustProxyHeaders}
	a.Pilots.OnStatus = a.Delivery.OnPilotStatus
	if rdb != nil {
		a.background = append(a.background, a.Hub.RunRedis)
	}
	// Operations (step 13): alerts, crash reports, the AI engineer's console, live-connection signal.
	a.Ops = &ops.Service{Pool: pool, Notify: a.Notify, Limiter: a.Limiter, TrustProxy: cfg.TrustProxyHeaders}
	a.AIAdmin = &sentinel.Admin{Store: &sentinel.Store{Pool: pool, Box: a.SettingsBox}, Tokens: a.Tokens,
		TrustProxy: cfg.TrustProxyHeaders, Production: cfg.IsProduction(), Settings: a.Settings, Flags: a.Flags}
	a.background = append(a.background, a.reportConnections)
	a.background = append(a.background, a.Telegram.Run) // polling, or keeping the webhook registered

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
	a.periodic = append(a.periodic, a.Subscriptions.RegisterJobs(a.Worker)...)
	a.Notify.RegisterJobs(a.Worker)
	a.periodic = append(a.periodic, a.Notify.RegisterDaily(a.Worker)...)
	a.periodic = append(a.periodic, a.Support.RegisterJobs(a.Worker)...)
	a.Worker.Handle("refunds.auto_confirm", func(ctx context.Context, _ json.RawMessage) error { _, err := a.Refunds.AutoConfirm(ctx); return err })
	a.Worker.Handle("refunds.remind", func(ctx context.Context, _ json.RawMessage) error { _, err := a.Refunds.Remind(ctx); return err })
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "refunds.auto_confirm", Every: time.Hour}, jobs.Periodic{Kind: "refunds.remind", Every: 15 * time.Minute})
	// Unpaid token top-ups are closed after payments.topup_expire_hours (MASTER_PROMPT 5.20 step 6).
	a.Worker.Handle("payments.expire_topups", func(ctx context.Context, _ json.RawMessage) error { _, err := a.Payments.ExpireTopups(ctx); return err })
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "payments.expire_topups", Every: time.Hour})
	// Print files go a set time after the order is finished, unused uploads after a day.
	a.Worker.Handle("printing.cleanup", a.Printing.Cleanup)
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "printing.cleanup", Every: 15 * time.Minute})
	a.periodic = append(a.periodic, a.Batch.RegisterJobs(a.Worker)...)
	a.periodic = append(a.periodic, a.AIOps.RegisterJobs(a.Worker)...)
	a.Worker.Handle("media.check_broken", func(ctx context.Context, _ json.RawMessage) error {
		n, err := a.Media.CheckBroken(ctx)
		if n > 0 {
			slog.Warn("broken media found", "count", n)
		}
		return err
	})
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "media.check_broken", Every: 24 * time.Hour})
	a.MLExport = &mlexport.Service{Pool: a.Pool, Settings: a.Settings, Store: a.Media, Tokens: a.Tokens, NewKey: media.PrivateKey, Hash: a.Merch.HashID}
	a.periodic = append(a.periodic, a.MLExport.RegisterJobs(a.Worker)...)
	a.Worker.Handle("ops.alert", a.Ops.HandleAlert)
	a.Worker.Handle("ops.retention", a.Ops.Retention)
	a.periodic = append(a.periodic, jobs.Periodic{Kind: "ops.retention", Every: 24 * time.Hour})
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
		// Sentinel's money_integrity check reads this signal.
		return ops.Signal(ctx, a.Pool, "money_integrity", "", len(problems) == 0, int64(len(problems)), strings.Join(problems, "; "))
	})
	// Merchandising jobs: listing facts every few seconds, promotion starts and ends every minute, a
	// nightly full refresh (sales and ratings), daily ad charges and the attribution clean-up.
	a.Worker.Handle(listing.JobRefresh, func(ctx context.Context, _ json.RawMessage) error { _, err := a.Listing.Refresh(ctx); return err })
	a.Worker.Handle(listing.JobTick, func(ctx context.Context, _ json.RawMessage) error { return a.Listing.Tick(ctx) })
	a.Worker.Handle(listing.JobNightly, func(ctx context.Context, _ json.RawMessage) error { return a.Listing.Nightly(ctx) })
	a.Worker.Handle(merch.JobCampaignPush, a.Merch.CampaignPush)
	a.Worker.Handle(merch.JobCleanup, a.Merch.Cleanup)
	a.Worker.Handle(ads.JobDaily, a.Ads.Daily)
	a.periodic = append(a.periodic, jobs.Periodic{Kind: listing.JobRefresh, Every: 10 * time.Second},
		jobs.Periodic{Kind: listing.JobTick, Every: time.Minute}, jobs.Periodic{Kind: listing.JobNightly, Every: 24 * time.Hour},
		jobs.Periodic{Kind: merch.JobCleanup, Every: 24 * time.Hour}, jobs.Periodic{Kind: ads.JobDaily, Every: time.Hour})
	a.periodic = append(a.periodic, a.Signals.RegisterJobs(a.Worker)...)
	a.Extras = &extras.Service{Pool: pool, Tokens: a.Tokens, Settings: a.Settings, Catalog: a.Catalog, Cache: a.Cache, Notify: a.Notify,
		Tracking: a.Tracking, Media: a.Media, Hash: a.Merch.HashID, CallerID: a.Shop.CallerID}
	a.periodic = append(a.periodic, a.Extras.RegisterJobs(a.Worker)...)
	a.Lists = &lists.Service{Pool: pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders, Changed: a.Merch.Changed}
	a.periodic = append(a.periodic, a.Lists.RegisterJobs(a.Worker)...)
	a.periodic = append(a.periodic, a.Studio.RegisterJobs(a.Worker)...)
	a.PartnerApp = &partnerapp.Service{Pool: pool, Tokens: a.Tokens, Settings: a.Settings, Notify: a.Notify, TrustProxy: a.Config.TrustProxyHeaders,
		Promo: &promo.Admin{Pool: pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders, Settings: a.Settings, StoreServices: a.Catalog.StoreServices,
			Changed: a.Merch.Changed}}
	a.periodic = append(a.periodic, a.PartnerApp.RegisterJobs(a.Worker)...)
	a.periodic = append(a.periodic, a.Orders.RegisterSocietyJobs(a.Worker)...)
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

// seedsFrom maps the provider choices in the environment, and every HL_SET_<KEY> variable, to the
// console settings they seed (a value saved in the console wins). HL_SET_ wins over the old names.
func seedsFrom(cfg *config.Config) (map[string]string, error) {
	seeds := map[string]string{
		"sms.driver":        cfg.SMSDriver,
		"payments.provider": cfg.PaymentsProvider,
		"maps.provider":     cfg.MapsProvider,
		"mandates.provider": cfg.MandatesProvider,
		"payouts.provider":  cfg.PayoutsProvider,
	}
	env, err := settings.EnvSeeds(os.Environ(), cfg.IsProduction())
	if err != nil {
		return nil, err
	}
	for k, v := range env {
		seeds[k] = v
	}
	return seeds, nil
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
		n, err := partners.ExpireDocuments(ctx, a.Pool)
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

	// Health for outside uptime monitors (5.20 step 6): 200 only when this server, PostgreSQL and
	// Valkey all answer; otherwise 503. The answer says only "ok" or "unhealthy" (nothing internal).
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		healthy := a.Pool.Ping(ctx) == nil
		if p, ok := a.Cache.(interface{ Ping(context.Context) error }); ok && healthy {
			healthy = p.Ping(ctx) == nil
		}
		if !healthy {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	// Readiness: the database answers.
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
	(&services.HTTP{Catalog: a.Catalog, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders, Changed: a.Experience.Changed, Settings: a.Settings,
		Pictures: func(ctx context.Context, ids []string) (map[string]*media.View, error) {
			return a.Media.Cards(ctx, a.Pool, ids)
		}}).Routes(mux)
	(&switchboard.Admin{Pool: a.Pool, Tokens: a.Tokens, Settings: a.Settings}).Routes(mux)
	(&integrations.Board{Pool: a.Pool, Settings: a.Settings, Tokens: a.Tokens, Telegram: a.Telegram, Zoho: a.Payments.Zoho, Maps: a.Maps,
		PublicBaseURL: a.Config.PublicBaseURL, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&maps.HTTP{Maps: a.Maps, Tokens: a.Tokens, Limiter: a.Limiter}).Routes(mux)
	a.Shop.Routes(mux)
	a.Merch.Routes(mux)
	a.Studio.Routes(mux)
	a.Mascot.Routes(mux)
	a.Signals.Routes(mux)
	a.Extras.Routes(mux)
	a.Ads.Routes(mux)
	(&inventory.Service{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&pricecfg.Admin{Store: a.Pricing, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux, a.Tokens)
	(&pricecfg.Terms{Pool: a.Pool, Store: a.Pricing, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux, a.Tokens)
	(&tax.Admin{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&coins.HTTP{Pool: a.Pool, Tokens: a.Tokens}).Routes(mux)
	(&tokens.CouponAdmin{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	(&pilotdues.HTTP{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	a.Refunds.Routes(mux)
	(&promo.Admin{Pool: a.Pool, Tokens: a.Tokens, TrustProxy: a.Config.TrustProxyHeaders, Settings: a.Settings,
		StoreServices: a.Catalog.StoreServices, Changed: a.Merch.Changed}).Routes(mux)
	(&orders.HTTP{Orders: a.Orders, Tokens: a.Tokens}).Routes(mux)
	a.Payments.Routes(mux, a.Tokens)
	a.Payouts.Routes(mux, a.Tokens)
	a.Settle.InvoiceRoutes(mux, a.Tokens)
	a.Settle.TaxRoutes(mux, a.Tokens)
	a.Settle.RestoreRoutes(mux, a.Tokens)
	a.Settle.MandateRoutes(mux, a.Tokens)
	(&platform.Admin{Pool: a.Pool, Tokens: a.Tokens, Settings: a.Settings, Flags: a.Flags, TrustProxy: a.Config.TrustProxyHeaders}).Routes(mux)
	a.Delivery.Routes(mux)
	a.Bookings.Routes(mux)
	a.Health.Routes(mux)
	if a.MLExport != nil {
		a.MLExport.Routes(mux)
	}
	a.Logistics.Routes(mux)
	a.Subscriptions.Routes(mux)
	a.Media.Routes(mux)
	a.Notify.Routes(mux, a.Tokens)
	a.Telegram.Routes(mux)
	a.Support.Routes(mux)
	a.Experience.Routes(mux)
	a.AIOps.Routes(mux)
	a.Ops.Routes(mux)
	a.Printing.Routes(mux)
	(&money.Service{Pool: a.Pool, Tokens: a.Tokens, Settings: a.Settings}).Routes(mux)
	a.Lists.Routes(mux)
	a.PartnerApp.Routes(mux)
	a.Updates.Routes(mux)
	a.AIAdmin.Routes(mux)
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
		httpx.Gzip(),
		httpx.Recover(),
		httpx.SecurityHeaders(a.Config.IsProduction()),
		httpx.CORS(a.Config.AllowedOrigins),
		httpx.CSRFGuard(a.Config.AllowedOrigins),
		// General flood protection per IP; sensitive routes have tighter limits of their own.
		a.Limiter.PerIPFunc("all", func() int { return int(a.Settings.Int("security.requests_per_minute_per_ip")) }, time.Minute),
		a.maintenance,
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

// reportConnections writes this server's health every minute for Sentinel's watchdog (each API
// server reports under its own host name): live connections, 5xx answers and panics in the last
// minute (with the newest panic's scrubbed stack), and the goroutine count.
func (a *App) reportConnections(ctx context.Context) {
	host, _ := os.Hostname()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var lastErrors, lastPanics int64
	for {
		errors5xx, panics := httpx.ServerErrors.Load(), httpx.Panics.Load()
		newErrors, newPanics := errors5xx-lastErrors, panics-lastPanics
		lastErrors, lastPanics = errors5xx, panics
		trace := ""
		if newPanics > 0 {
			trace = httpx.LastPanic() // ops.Signal scrubs personal data before saving
		}
		for _, sig := range []struct {
			name   string
			ok     bool
			value  int64
			detail string
		}{
			{"websockets", true, int64(a.Hub.Connected()), ""},
			{"http_5xx", newErrors == 0, newErrors, ""},
			{"panics", newPanics == 0, newPanics, trace},
			{"api_runtime", true, int64(runtime.NumGoroutine()), "goroutines"},
		} {
			if err := ops.Signal(ctx, a.Pool, sig.name, host, sig.ok, sig.value, sig.detail); err != nil && ctx.Err() == nil {
				slog.Warn("could not report server health", "signal", sig.name, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// deriveKey makes a separate signing key for one purpose from a server secret, so a link signature
// can never be replayed as a login token (or the other way round).
func deriveKey(secret []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(purpose))
	return mac.Sum(nil)
}
