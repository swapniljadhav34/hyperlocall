// Package integrations is the console's Connections switchboard: one page for every outside service
// HyperLocall uses (the Master Service Switchboard in package switchboard is a different page: it
// takes business services such as groceries or parcels live). The services here:
// Telegram (login codes and alerts), WhatsApp, Zoho Payments, Razorpay, address search (Google or
// Ola), the map file, our own road engine (OSRM), Firebase push, Play Integrity, UPI payments and
// the public address (domain behind Cloudflare). For each it shows whether it is off, ready or
// waiting for keys, which keys are missing, where to get them, and a Test button that talks to the
// service. Keys are saved through the platform settings (owner only, sealed at rest, audited); this
// package never stores a key itself, except Zoho's refresh token made by its Connect button.
package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/integrity"
	"hyperlocall/internal/maps"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/payments"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/telegram"
)

// States of a service.
const (
	StateOff       = "off"
	StateReady     = "ready"
	StateNeedsKeys = "needs_keys"
)

// Board serves the Connections switchboard.
type Board struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Tokens   *auth.Tokens
	Telegram *telegram.Bot
	Zoho     payments.ZohoGateway
	Maps     *maps.Service
	// PublicBaseURL is the API's public address (PUBLIC_BASE_URL), for the webhook addresses.
	PublicBaseURL string
	// TrustProxy makes ClientIP read X-Forwarded-For.
	TrustProxy bool
	// Client makes the test calls (20-second timeout when nil).
	Client *http.Client

	mu   sync.Mutex
	last map[string]TestResult
	// zohoStates are the open "Connect with Zoho" sign-ins (zohoconnect.go).
	zohoStates map[string]zohoState
}

// TestResult is the last Test of a service (kept in memory until the server restarts).
type TestResult struct {
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// Entry is one service as the console shows it.
type Entry struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	What  string `json:"what"`
	Where string `json:"where"`
	// Switch is the setting that turns it on or picks its mode ("" = none).
	Switch string `json:"switch,omitempty"`
	// State is off, ready or needs_keys; Missing names what is still needed.
	State    string            `json:"state"`
	Missing  []string          `json:"missing,omitempty"`
	Note     string            `json:"note,omitempty"`
	Links    map[string]string `json:"links,omitempty"`
	Testable bool              `json:"testable"`
	Connect  bool              `json:"connect,omitempty"`
	LastTest *TestResult       `json:"last_test,omitempty"`
	// Settings are this service's settings (secrets only as saved or not, with a hint).
	Settings []settings.View `json:"settings"`
}

// service describes one outside service.
type service struct {
	key, name, what, where string
	sw                     string
	keys                   []string
	connect                bool
	state                  func(b *Board) (string, []string, string)
	links                  func(b *Board) map[string]string
	test                   func(ctx context.Context, b *Board) (string, error)
}

// get reads a setting.
func (b *Board) get(key string) string { return b.Settings.Text(key) }

// missing names the labels of the keys among want that are empty.
func (b *Board) missing(want ...string) []string {
	var m []string
	for _, k := range want {
		if b.get(k) == "" {
			label := k
			if d, ok := settings.Lookup(k); ok && d.Label != "" {
				label = d.Label
			}
			m = append(m, label)
		}
	}
	return m
}

// readyUnless is ready when nothing is missing.
func readyUnless(m []string, note string) (string, []string, string) {
	if len(m) > 0 {
		return StateNeedsKeys, m, note
	}
	return StateReady, nil, note
}

// hook is a webhook address on the public API.
func (b *Board) hook(path string) string { return strings.TrimRight(b.PublicBaseURL, "/") + path }

// services lists the connections in the order the console shows it.
func (b *Board) services() []service {
	return []service{
		{key: "telegram", name: "Telegram", what: "Login codes and alerts for customers, shops, riders and the team. No SMS.",
			where: "In Telegram open @BotFather, send /newbot and follow it: you get the bot token and the bot's username. Webhook secret: any 32 letters and digits you make up.",
			sw:    "telegram.mode", keys: []string{"telegram.bot_token", "telegram.bot_username", "telegram.webhook_secret", "telegram.notes", "login.otp_channel"},
			state: func(b *Board) (string, []string, string) {
				switch b.get("telegram.mode") {
				case telegram.ModeOff:
					return StateOff, nil, "Nobody can get a login code while this is off."
				case telegram.ModeFake:
					return StateReady, nil, "Fake mode: codes stay in the server (development only)."
				case telegram.ModeWebhook:
					return readyUnless(b.missing("telegram.bot_token", "telegram.bot_username", "telegram.webhook_secret"), "Webhook mode: Telegram calls this server's public https address.")
				}
				return readyUnless(b.missing("telegram.bot_token", "telegram.bot_username"), "Polling mode: works without a public address (testing).")
			},
			links: func(b *Board) map[string]string { return map[string]string{"webhook": b.hook(telegram.WebhookPath)} },
			test: func(ctx context.Context, b *Board) (string, error) {
				if b.Telegram == nil {
					return "", errors.New("the bot is not wired")
				}
				return b.Telegram.Check(ctx)
			}},
		{key: "whatsapp", name: "WhatsApp (optional)", what: "Order updates and alerts on WhatsApp when push did not reach someone, and login codes when the login channel allows it.",
			where: "Meta Business Suite → WhatsApp → API Setup: the phone number ID and a permanent access token (System User). Approved templates: one for order updates, one for login codes. App secret: Meta app → Settings → Basic.",
			sw:    "whatsapp.provider", keys: []string{"whatsapp.phone_number_id", "whatsapp.access_token", "whatsapp.app_secret", "whatsapp.verify_token", "whatsapp.template_name", "whatsapp.otp_template_name", "whatsapp.template_language"},
			state: func(b *Board) (string, []string, string) {
				switch b.get("whatsapp.provider") {
				case "meta":
					return readyUnless(b.missing("whatsapp.phone_number_id", "whatsapp.access_token", "whatsapp.template_name"), "")
				case "fake":
					return StateReady, nil, "Fake mode: messages are recorded, not sent."
				}
				return StateOff, nil, "Telegram carries everything while WhatsApp is off."
			},
			links: func(b *Board) map[string]string { return map[string]string{"webhook": b.hook("/v1/webhooks/whatsapp")} },
			test:  testWhatsApp},
		{key: "zoho", name: "Zoho Payments", what: "\"Pay online\" at checkout (UPI, card, net banking), beside direct UPI to the shop. Zoho confirms the payment by itself; the shop is paid in its payout.",
			where: "Sandbox portal paymentssandbox.zoho.in: Settings → Account Details for the account ID; Settings → Developer Space for the API key (Generate API Key) and, under Webhooks, add the webhook address below (events payment.succeeded and payment.failed) to get the signing key. Client ID and secret: api-console.zoho.in → Add client → Server-based Applications, with the Zoho return address below as its Authorized Redirect URI. Save the keys, choose sandbox, then press Connect and allow access in Zoho.",
			sw:    payments.ZohoMode, connect: true,
			keys: []string{payments.ZohoAccountID, payments.ZohoAPIKey, payments.ZohoClientID, payments.ZohoClientSecret, payments.ZohoRefreshToken, payments.ZohoWebhookKey,
				payments.ZohoAPIBase, payments.ZohoAccountsBase},
			state: func(b *Board) (string, []string, string) {
				switch b.Zoho.Mode() {
				case "sandbox", "live":
					note := "Sandbox: test money only."
					if b.Zoho.Mode() == "live" {
						note = "Live: real money."
					}
					return readyUnless(b.missing(payments.ZohoAccountID, payments.ZohoAPIKey, payments.ZohoClientID, payments.ZohoClientSecret, payments.ZohoRefreshToken, payments.ZohoWebhookKey), note)
				case "fake":
					return StateReady, nil, "Fake mode: a pretend pay page (development only)."
				}
				return StateOff, nil, "Customers pay the shop by UPI, at the door or in cash."
			},
			links: func(b *Board) map[string]string {
				return map[string]string{"webhook": b.hook("/v1/webhooks/zoho"), "return address": b.hook(zohoCallbackPath)}
			},
			test: func(ctx context.Context, b *Board) (string, error) {
				if b.Zoho.Mode() == "fake" {
					return "fake mode: nothing to call", nil
				}
				z := b.Zoho.API()
				if z == nil {
					return "", errors.New("Zoho Payments is off: choose sandbox or live first")
				}
				err := z.Check(ctx)
				if err == nil {
					return "signed in to Zoho and read the payments list", nil
				}
				// Zoho's reference does not give the sandbox API address: try the other one and say so.
				used := strings.TrimRight(z.APIBase, "/")
				if used == "" {
					used = payments.ZohoLiveAPIBase
				}
				other := payments.ZohoSandboxAPIBase
				if used == payments.ZohoSandboxAPIBase {
					other = payments.ZohoLiveAPIBase
				}
				if err2 := z.WithAPIBase(other).Check(ctx); err2 == nil {
					return "", fmt.Errorf("Zoho answers at %s, not at %s: set the API address key to %s and save", other, used, other)
				}
				return "", err
			}},
		{key: "razorpay", name: "Razorpay (kept off)", what: "Card and EMI payments for categories that allow them. Zoho is the online option for this launch.",
			where: "Razorpay Dashboard → Settings → API keys (test keys first), and Webhooks for the webhook secret.",
			sw:    "payments.allow_platform_collection_for_retail", keys: []string{"payments.razorpay_key_id", "payments.razorpay_key_secret", "payments.razorpay_webhook_secret"},
			state: func(b *Board) (string, []string, string) {
				if b.get("payments.allow_platform_collection_for_retail") != "true" {
					return StateOff, nil, ""
				}
				return readyUnless(b.missing("payments.razorpay_key_id", "payments.razorpay_key_secret", "payments.razorpay_webhook_secret"), "")
			},
			links: func(b *Board) map[string]string { return map[string]string{"webhook": b.hook("/v1/webhooks/razorpay")} },
			test:  testRazorpay},
		{key: "address_search", name: "Address search (Google or Ola, optional)", what: "Search suggestions and street names for a dropped pin. With \"own\" the customer drops a pin and types house, street and landmark; nothing is paid.",
			where: "Google: console.cloud.google.com → APIs → Geocoding + Places, an API key limited to the server's address. Ola: maps.olakrutrim.com → API key.",
			sw:    "maps.provider", keys: []string{"maps.google_api_key", "maps.ola_api_key", "maps.paid_paused", "maps.daily_limit_geocode", "maps.daily_limit_autocomplete", "maps.daily_limit_place_details"},
			state: func(b *Board) (string, []string, string) {
				switch b.get("maps.provider") {
				case "google":
					return readyUnless(b.missing("maps.google_api_key"), "Google: suggestions on, paid per request within the daily limits.")
				case "ola":
					return readyUnless(b.missing("maps.ola_api_key"), "Ola: suggestions on, paid per request within the daily limits.")
				case "fake":
					return StateReady, nil, "Fake mode: invented addresses (development only)."
				}
				return StateReady, nil, "Own: no paid service; pin plus typed address."
			},
			test: func(ctx context.Context, b *Board) (string, error) {
				if b.Maps == nil {
					return "", errors.New("maps are not wired")
				}
				name, err := b.Maps.CheckSearch(ctx)
				if errors.Is(err, maps.ErrNoAddressSearch) && name == "own" {
					return "own mode: no address search (by design); no delivery zone covers the Pune test point yet", nil
				}
				if err != nil {
					return "", fmt.Errorf("%s: %w", name, err)
				}
				return name + " answered for a Pune test point", nil
			}},
		{key: "storage", name: "File storage (Cloudflare R2)", what: "Product photos, shop documents, prescriptions and invoices. Production keeps them in Cloudflare R2 (private files stay private); \"local\" is for testing on one machine.",
			where: "Cloudflare dashboard → R2 → create two buckets (public for product photos, private for documents) → Manage R2 API Tokens → create a token with read and write on them: it gives the access key ID, the secret and the endpoint https://<account>.r2.cloudflarestorage.com.",
			sw:    "media.storage", keys: []string{"media.r2_endpoint", "media.r2_access_key_id", "media.r2_secret_access_key", "media.r2_public_bucket", "media.r2_private_bucket"},
			state: func(b *Board) (string, []string, string) {
				if b.get("media.storage") != "r2" {
					return StateNeedsKeys, []string{"R2 (production refuses local storage)"}, "Local: files are kept on this server (testing only)."
				}
				return readyUnless(b.missing("media.r2_endpoint", "media.r2_access_key_id", "media.r2_secret_access_key", "media.r2_public_bucket", "media.r2_private_bucket"), "")
			}},
		{key: "map_file", name: "Map display (our own map file)", what: "The map picture in the apps, from a Maharashtra map file we host ourselves (no paid map tiles).",
			where: "Build it with deploy/maps/build_pmtiles.sh, host it (for example on Cloudflare R2), and paste its https address.",
			keys:  []string{"maps.pmtiles_url", "maps.glyphs_url", "maps.attribution"},
			state: func(b *Board) (string, []string, string) {
				return readyUnless(b.missing("maps.pmtiles_url"), "")
			},
			test: func(ctx context.Context, b *Board) (string, error) {
				return headOK(ctx, b, b.get("maps.pmtiles_url"))
			}},
		{key: "osrm", name: "Road engine (our own OSRM)", what: "Real road distance, delivery fees and the rider's route, from our own OSRM built from the Maharashtra map. Required in production.",
			where: "Run deploy/osrm/prepare.sh once (Maharashtra), start the osrm service in deploy/compose.prod.yml, and use its address (http://osrm:5000 inside Docker).",
			keys:  []string{"routing.osrm_url", "routing.osrm_bicycle_url", "routing.vroom_url"},
			state: func(b *Board) (string, []string, string) {
				return readyUnless(b.missing("routing.osrm_url"), "")
			},
			test: testOSRM},
		{key: "push", name: "Push notifications (Firebase)", what: "Alerts that arrive with the app closed: new orders for shops, job offers for riders, order updates for customers.",
			where: "console.firebase.google.com → your project → Project settings → Service accounts → Generate new private key (paste the JSON here). Each app also needs its google-services.json (see the go-live guide).",
			sw:    "push.fcm_on", keys: []string{"push.fcm_service_account_json"},
			state: func(b *Board) (string, []string, string) {
				if b.get("push.fcm_on") != "true" {
					return StateOff, nil, "Alerts reach open apps and Telegram only."
				}
				return readyUnless(b.missing("push.fcm_service_account_json"), "")
			},
			test: func(ctx context.Context, b *Board) (string, error) {
				raw := b.Settings.Secret("push.fcm_service_account_json")
				if raw == "" {
					return "", errors.New("the service account JSON is not saved")
				}
				f, err := notify.NewFCM([]byte(raw))
				if err != nil {
					return "", err
				}
				if err := f.Check(ctx); err != nil {
					return "", err
				}
				return "signed in to Firebase with the service account", nil
			}},
		{key: "integrity", name: "Play Integrity (app check)", what: "Checks that sign-in requests come from our real Android apps. \"warn\" lets directly shared APKs sign in (counted in the daily budget).",
			where: "Google Play Console → App integrity → link a Google Cloud project; that project's service account JSON goes here, with the app package names.",
			sw:    "login.integrity_check", keys: []string{"pilots.device_check", "login.android_packages", "pilots.play_integrity_json"},
			state: func(b *Board) (string, []string, string) {
				switch b.get("login.integrity_check") {
				case "required":
					return readyUnless(b.missing("pilots.play_integrity_json", "login.android_packages"), "Required: only Play Store installs can sign in.")
				case "warn":
					return StateReady, nil, "Warn: shared APKs can sign in; the key is optional."
				}
				return StateOff, nil, ""
			},
			test: func(ctx context.Context, b *Board) (string, error) {
				raw := b.Settings.Secret("pilots.play_integrity_json")
				if raw == "" {
					return "", errors.New("no service account JSON saved (fine in warn mode)")
				}
				g, err := integrity.NewGoogle([]byte(raw))
				if err != nil {
					return "", err
				}
				if err := g.Check(ctx); err != nil {
					return "", err
				}
				return "signed in to Google with the service account", nil
			}},
		{key: "upi", name: "UPI payments", what: "Direct UPI to each shop's own UPI ID (the default at checkout), and the platform's UPI ID for parcels and token top-ups.",
			where: "Platform UPI ID: your business bank's UPI ID. Bank callback secret: at least 16 letters and digits, shared with the bank adapter (leave for later if finance confirms by hand).",
			sw:    "payments.provider", keys: []string{"payments.platform_vpa", "payments.platform_payee_name", "payments.bank_callback_secret", "payments.utr_claims_per_hour"},
			state: func(b *Board) (string, []string, string) {
				if b.get("payments.provider") != "live" {
					return StateReady, nil, "Fake mode: pretend money (development only; production refuses it)."
				}
				m := b.missing("payments.platform_vpa")
				if len(b.get("payments.bank_callback_secret")) < 16 {
					m = append(m, "Bank callback secret (16+ characters)")
				}
				return readyUnless(m, "Live: shops confirm direct UPI themselves; finance confirms platform UPI.")
			}},
		{key: "domain", name: "Public address (domain and Cloudflare)", what: "The https address the apps, Telegram and Zoho use to reach this server (a Cloudflare Tunnel during testing).",
			where: "Set PUBLIC_BASE_URL in deploy/.env to https://api.<your domain>, point a Cloudflare Tunnel at the API, then restart. Paste the webhook addresses below into Telegram (automatic), Zoho and WhatsApp.",
			state: func(b *Board) (string, []string, string) {
				if !strings.HasPrefix(b.PublicBaseURL, "https://") {
					return StateNeedsKeys, []string{"PUBLIC_BASE_URL (https)"}, "Now: " + b.PublicBaseURL
				}
				return StateReady, nil, b.PublicBaseURL
			},
			links: func(b *Board) map[string]string {
				return map[string]string{"api": b.PublicBaseURL, "telegram": b.hook(telegram.WebhookPath), "zoho": b.hook("/v1/webhooks/zoho"),
					"whatsapp": b.hook("/v1/webhooks/whatsapp"), "razorpay": b.hook("/v1/webhooks/razorpay")}
			}},
	}
}

// Routes registers the Connections switchboard. Reading: any admin. Testing: owner or ops.
// Connect: owner.
func (b *Board) Routes(mux *http.ServeMux) {
	anyAdmin := b.Tokens.Require([]string{auth.KindAdmin})
	ops := b.Tokens.Require([]string{auth.KindAdmin}, auth.RoleOps)
	owner := b.Tokens.Require([]string{auth.KindAdmin}, auth.RoleOwner)
	mux.Handle("GET /v1/admin/connections", anyAdmin(http.HandlerFunc(b.list)))
	mux.Handle("POST /v1/admin/connections/{key}/test", ops(http.HandlerFunc(b.runTest)))
	mux.Handle("POST /v1/admin/connections/zoho/connect", owner(http.HandlerFunc(b.zohoConnect)))
	mux.Handle("POST /v1/admin/connections/zoho/start", owner(http.HandlerFunc(b.zohoStart)))
	mux.HandleFunc("GET "+zohoCallbackPath, b.zohoCallback)
}

// entries builds the console's list.
func (b *Board) entries() []Entry {
	views := map[string]settings.View{}
	for _, v := range b.Settings.Views() {
		views[v.Key] = v
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []Entry
	for _, s := range b.services() {
		state, missing, note := s.state(b)
		e := Entry{Key: s.key, Name: s.name, What: s.what, Where: s.where, Switch: s.sw, State: state, Missing: missing, Note: note,
			Testable: s.test != nil, Connect: s.connect, Settings: []settings.View{}}
		if s.links != nil {
			e.Links = s.links(b)
		}
		for _, k := range append([]string{s.sw}, s.keys...) {
			if v, ok := views[k]; ok && k != "" {
				e.Settings = append(e.Settings, v)
			}
		}
		if r, ok := b.last[s.key]; ok {
			r := r
			e.LastTest = &r
		}
		out = append(out, e)
	}
	return out
}

// list returns every service with its state.
func (b *Board) list(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"services": b.entries(), "production": b.Settings.IsProduction(),
		"encryption_ready": b.Settings.Box != nil, "public_base_url": b.PublicBaseURL})
}

// runTest runs one service's Test (20 seconds at most) and keeps the answer.
func (b *Board) runTest(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var svc *service
	for _, s := range b.services() {
		if s.key == key {
			s := s
			svc = &s
		}
	}
	if svc == nil || svc.test == nil {
		httpx.WriteError(w, r, httpx.NotFound("No such service to test."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	msg, err := svc.test(ctx, b)
	res := TestResult{OK: err == nil, Message: msg, At: time.Now().UTC()}
	if err != nil {
		res.Message = cleanError(err)
	}
	b.mu.Lock()
	if b.last == nil {
		b.last = map[string]TestResult{}
	}
	b.last[key] = res
	b.mu.Unlock()
	httpx.WriteJSON(w, http.StatusOK, res)
}

// cleanError keeps an error short and free of addresses that could carry keys.
func cleanError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

// zohoConnect turns the Zoho Self Client's one-time code into a refresh token and saves it (sealed).
// The client ID and secret must be saved first. Body: {"code":"1000.abc..."}.
func (b *Board) zohoConnect(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	code := strings.TrimSpace(in.Code)
	if code == "" || len(code) > 300 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_code", "Paste the code from the Zoho API console."))
		return
	}
	if m := b.missing(payments.ZohoClientID, payments.ZohoClientSecret); len(m) > 0 {
		httpx.WriteError(w, r, httpx.Unprocessable("zoho_client_missing", "Save the Zoho client ID and client secret first."))
		return
	}
	z := &payments.Zoho{ClientID: b.get(payments.ZohoClientID), ClientSecret: b.Settings.Secret(payments.ZohoClientSecret),
		AccountsBase: b.get(payments.ZohoAccountsBase), Client: b.client()}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	token, err := z.ExchangeCode(ctx, code, "")
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("zoho_connect_failed", "Zoho did not accept the code: "+cleanError(err)+". Codes last a few minutes: make a new one and paste it at once."))
		return
	}
	err = db.WithTx(r.Context(), b.Pool, func(tx pgx.Tx) error {
		changed, err := b.Settings.Save(r.Context(), tx, []settings.Change{{Key: payments.ZohoRefreshToken, Value: token}}, p.ID)
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: httpx.ClientIP(r, b.TrustProxy), Action: "zoho_connect",
			Entity: "platform_settings", Details: map[string]any{"changed": changed}})
	})
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("invalid_settings", err.Error()))
		return
	}
	b.Settings.Invalidate()
	b.list(w, r)
}

// client is the HTTP client for tests.
func (b *Board) client() *http.Client {
	if b.Client != nil {
		return b.Client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// getJSON GETs a URL with optional headers and decodes a JSON answer.
func getJSON(ctx context.Context, b *Board, u string, header http.Header, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := b.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	return resp.StatusCode, nil
}

// testWhatsApp reads the phone number's details from Meta.
func testWhatsApp(ctx context.Context, b *Board) (string, error) {
	if b.get("whatsapp.provider") != "meta" {
		return "", errors.New("choose meta first")
	}
	id, token := b.get("whatsapp.phone_number_id"), b.Settings.Secret("whatsapp.access_token")
	if id == "" || token == "" {
		return "", errors.New("the phone number ID and access token are needed")
	}
	var out struct {
		Display  string `json:"display_phone_number"`
		Verified string `json:"verified_name"`
		Error    struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	status, err := getJSON(ctx, b, "https://graph.facebook.com/v21.0/"+url.PathEscape(id)+"?fields=display_phone_number,verified_name",
		http.Header{"Authorization": {"Bearer " + token}}, &out)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("meta answered %d: %s", status, out.Error.Message)
	}
	return "connected: " + out.Verified + " " + out.Display, nil
}

// testRazorpay reads one order with the keys.
func testRazorpay(ctx context.Context, b *Board) (string, error) {
	id, secret := b.get("payments.razorpay_key_id"), b.Settings.Secret("payments.razorpay_key_secret")
	if id == "" || secret == "" {
		return "", errors.New("the key id and secret are needed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.razorpay.com/v1/orders?count=1", nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(id, secret)
	resp, err := b.client().Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("razorpay answered %d", resp.StatusCode)
	}
	return "keys accepted by Razorpay", nil
}

// testOSRM asks our OSRM for a short Pune route.
func testOSRM(ctx context.Context, b *Board) (string, error) {
	base := strings.TrimRight(b.get("routing.osrm_url"), "/")
	if base == "" {
		return "", errors.New("the OSRM address is not set")
	}
	var out struct {
		Code   string `json:"code"`
		Routes []struct {
			Distance float64 `json:"distance"`
		} `json:"routes"`
	}
	status, err := getJSON(ctx, b, base+"/route/v1/driving/73.8567,18.5204;73.8077,18.5590?overview=false", nil, &out)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK || out.Code != "Ok" || len(out.Routes) == 0 {
		return "", fmt.Errorf("OSRM answered %d %s (is the Maharashtra map loaded?)", status, out.Code)
	}
	return fmt.Sprintf("Pune test route: %.1f km by road", out.Routes[0].Distance/1000), nil
}

// headOK checks that a hosted file answers.
func headOK(ctx context.Context, b *Board, u string) (string, error) {
	if !strings.HasPrefix(u, "https://") {
		return "", errors.New("the map file address must start with https://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Range", "bytes=0-15")
	resp, err := b.client().Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", fmt.Errorf("the map file answered %d", resp.StatusCode)
	}
	return "the map file answers", nil
}
