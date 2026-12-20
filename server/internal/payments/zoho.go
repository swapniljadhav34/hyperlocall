package payments

// Zoho Payments (India): a second online gateway beside Razorpay, for UPI, cards and net banking.
// The owner turns it on in the console's Connections switchboard: "sandbox" for test money first, then "live".
// Keys come from the Zoho console:
//   - Account ID: Zoho Payments → Settings → Account Details (the sandbox portal has its own).
//   - API key (for the checkout widget): Settings → Developer Space.
//   - Client ID and secret: api-console.zoho.in, a "Self Client"; the Connections switchboard turns its one-time
//     code into a refresh token (scopes ZohoPay.* for live, ZohoPaySandbox.* for the sandbox).
//   - Webhook signing key: Developer Space → Webhooks (event payment.succeeded, refund.*).
// Only the server talks to Zoho's API; a payment counts only after the server reads it back from
// Zoho (status succeeded, our reference, the exact amount). The phone and the browser are never
// trusted with that.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"hyperlocall/internal/settings"
)

// Zoho settings keys.
const (
	ZohoMode         = "payments.zoho_mode"
	ZohoAccountID    = "payments.zoho_account_id"
	ZohoAPIKey       = "payments.zoho_api_key"
	ZohoClientID     = "payments.zoho_client_id"
	ZohoClientSecret = "payments.zoho_client_secret"
	ZohoRefreshToken = "payments.zoho_refresh_token"
	ZohoWebhookKey   = "payments.zoho_webhook_key"
	ZohoAPIBase      = "payments.zoho_api_base"
	ZohoAccountsBase = "payments.zoho_accounts_base"
)

func init() {
	g := "Zoho Payments"
	settings.Register(
		settings.Def{Key: ZohoMode, Group: g, Kind: settings.KindChoice, Default: "off", Options: []string{"off", "fake", "sandbox", "live"},
			NotInProduction: []string{"fake"},
			Label:           "Zoho Payments", Help: "off: not offered. sandbox: Zoho's test money (safe for the test launch). live: real money. fake: development only (a pretend page). When on, customers see \"Pay online\" beside direct UPI to the shop; the money reaches HyperLocall first and the shop gets it in its payout."},
		settings.Def{Key: ZohoAccountID, Group: g, Kind: settings.KindText, Default: "", Pattern: `^([0-9]{4,24})?$`, PatternHelp: "digits only, like 23137556",
			Label: "Zoho account ID", Help: "Zoho Payments → Settings → Account Details. The sandbox portal (paymentssandbox.zoho.in) has its own ID."},
		settings.Def{Key: ZohoAPIKey, Group: g, Kind: settings.KindText, Default: "", Pattern: `^([A-Za-z0-9._-]{8,200})?$`, PatternHelp: "the API key from Developer Space",
			Label: "Zoho API key (checkout widget)", Help: "Zoho Payments → Settings → Developer Space. It is shown to the customer's browser, so it is not secret."},
		settings.Def{Key: ZohoClientID, Group: g, Kind: settings.KindText, Default: "", Pattern: `^([A-Za-z0-9._-]{8,120})?$`, PatternHelp: "a client ID like 1000.ABC123…",
			Label: "Zoho client ID", Help: "api-console.zoho.in → Self Client. The sandbox needs its own client."},
		settings.Def{Key: ZohoClientSecret, Group: g, Kind: settings.KindSecret, Label: "Zoho client secret", Help: "Shown next to the client ID in api-console.zoho.in."},
		settings.Def{Key: ZohoRefreshToken, Group: g, Kind: settings.KindSecret, Label: "Zoho refresh token",
			Help: "Easiest: in the Connections switchboard paste the Self Client's one-time code and press Connect; the token is saved here by itself."},
		settings.Def{Key: ZohoWebhookKey, Group: g, Kind: settings.KindSecret, Label: "Zoho webhook signing key",
			Help: "Developer Space → Webhooks → View Signing Key. The webhook address is https://<your API domain>/v1/webhooks/zoho."},
		settings.Def{Key: ZohoAPIBase, Group: g, Kind: settings.KindText, Default: "https://payments.zoho.in/api/v1", Pattern: `^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._/-]*)?$`,
			PatternHelp: "an https address", Label: "Zoho API address", Help: "Leave as it is unless Zoho gives a different address for the sandbox."},
		settings.Def{Key: ZohoAccountsBase, Group: g, Kind: settings.KindText, Default: "https://accounts.zoho.in", Pattern: `^https://[A-Za-z0-9.-]+$`,
			PatternHelp: "an https address", Label: "Zoho sign-in address", Help: "accounts.zoho.in for India."},
	)
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		if m := get(ZohoMode); m == "sandbox" || m == "live" {
			if missing := zohoMissing(get); len(missing) > 0 {
				return []string{"Zoho Payments is on but needs: " + strings.Join(missing, ", ")}
			}
		}
		return nil
	})
}

// zohoMissing names the Zoho keys that are not set yet.
func zohoMissing(get settings.Getter) []string {
	var m []string
	for _, k := range []struct{ key, name string }{{ZohoAccountID, "account ID"}, {ZohoAPIKey, "API key"}, {ZohoClientID, "client ID"},
		{ZohoClientSecret, "client secret"}, {ZohoRefreshToken, "refresh token"}, {ZohoWebhookKey, "webhook signing key"}} {
		if get(k.key) == "" {
			m = append(m, k.name)
		}
	}
	return m
}

// ZohoPayment is a payment as Zoho reports it.
type ZohoPayment struct {
	ID, Status, SessionID, Reference, Method string
	AmountPaise, RefundedPaise               int64
}

// Zoho calls the Zoho Payments API for one account.
type Zoho struct {
	AccountID, ClientID, ClientSecret, RefreshToken string
	// APIBase is like https://payments.zoho.in/api/v1; AccountsBase like https://accounts.zoho.in.
	APIBase, AccountsBase string
	Client                *http.Client
}

// zohoTokens caches access tokens (they last about an hour) by client and refresh token.
var zohoTokens sync.Map

// zohoToken is one cached access token.
type zohoToken struct {
	value string
	until time.Time
}

// ZohoError is an answer from Zoho that is not a success (the message never carries our secrets).
type ZohoError struct {
	Status  int
	Code    string
	Message string
}

func (e *ZohoError) Error() string {
	return fmt.Sprintf("zoho answered %d: %s %s", e.Status, e.Code, e.Message)
}

// client is the HTTP client (15-second timeout when nil).
func (z *Zoho) client() *http.Client {
	if z.Client != nil {
		return z.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// tokenKey identifies the cached token of this client and refresh token (hashed, never logged).
func (z *Zoho) tokenKey() string {
	h := sha256.Sum256([]byte(z.ClientID + "|" + z.RefreshToken + "|" + z.AccountsBase))
	return hex.EncodeToString(h[:])
}

// oauth posts a form to Zoho's token endpoint.
func (z *Zoho) oauth(ctx context.Context, form url.Values) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(z.AccountsBase, "/")+"/oauth/v2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := z.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("zoho sign-in: %w", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
		return nil, &ZohoError{Status: resp.StatusCode, Code: "unreadable", Message: "Zoho's sign-in answer could not be read"}
	}
	if e, _ := out["error"].(string); e != "" || resp.StatusCode >= 300 {
		return nil, &ZohoError{Status: resp.StatusCode, Code: "oauth", Message: e}
	}
	return out, nil
}

// token returns a fresh access token (cached until shortly before it ends).
func (z *Zoho) token(ctx context.Context) (string, error) {
	key := z.tokenKey()
	if v, ok := zohoTokens.Load(key); ok {
		if t := v.(zohoToken); time.Now().Before(t.until) {
			return t.value, nil
		}
	}
	out, err := z.oauth(ctx, url.Values{"refresh_token": {z.RefreshToken}, "client_id": {z.ClientID}, "client_secret": {z.ClientSecret}, "grant_type": {"refresh_token"}})
	if err != nil {
		return "", err
	}
	tok, _ := out["access_token"].(string)
	if tok == "" {
		return "", &ZohoError{Status: 200, Code: "oauth", Message: "no access token in Zoho's answer"}
	}
	life := 3600.0
	if v, ok := out["expires_in"].(float64); ok && v > 120 {
		life = v
	}
	zohoTokens.Store(key, zohoToken{value: tok, until: time.Now().Add(time.Duration(life-300) * time.Second)})
	return tok, nil
}

// ExchangeCode turns a Self Client's one-time code into a refresh token (the Connections switchboard's Connect).
func (z *Zoho) ExchangeCode(ctx context.Context, code, redirectURI string) (string, error) {
	form := url.Values{"code": {strings.TrimSpace(code)}, "client_id": {z.ClientID}, "client_secret": {z.ClientSecret}, "grant_type": {"authorization_code"}}
	if redirectURI != "" { // the sign-in link flow; a Self Client code has none
		form.Set("redirect_uri", redirectURI)
	}
	out, err := z.oauth(ctx, form)
	if err != nil {
		return "", err
	}
	rt, _ := out["refresh_token"].(string)
	if rt == "" {
		return "", &ZohoError{Status: 200, Code: "oauth", Message: "Zoho gave no refresh token: make the code again with 'offline' access"}
	}
	return rt, nil
}

// Zoho API addresses. The sandbox address is not in Zoho's API reference (only the sandbox portal
// paymentssandbox.zoho.in is), so the Connections Test tries both and says which one answers.
const (
	ZohoLiveAPIBase    = "https://payments.zoho.in/api/v1"
	ZohoSandboxAPIBase = "https://paymentssandbox.zoho.in/api/v1"
)

// ZohoScopes are the permissions HyperLocall asks for: create and read payments and refunds.
// The sandbox uses the ZohoPaySandbox prefix instead of ZohoPay.
func ZohoScopes(mode string) string {
	prefix := "ZohoPay"
	if mode != "live" {
		prefix = "ZohoPaySandbox"
	}
	parts := []string{"payments.CREATE", "payments.READ", "refunds.CREATE", "refunds.READ"}
	for i, p := range parts {
		parts[i] = prefix + "." + p
	}
	return strings.Join(parts, ",")
}

// ZohoAuthURL is Zoho's sign-in page for connecting the account (the org OAuth flow): after the
// owner allows it, Zoho sends the browser to redirectURI with ?code=...&state=... The code lasts one
// minute, so the server swaps it at once. soid names the Zoho Payments account (zohopaysandbox.<id>
// for the sandbox, zohopay.<id> for live).
func ZohoAuthURL(accountsBase, clientID, accountID, mode, redirectURI, state string) string {
	soid := "zohopaysandbox." + accountID
	if mode == "live" {
		soid = "zohopay." + accountID
	}
	q := url.Values{"scope": {ZohoScopes(mode)}, "client_id": {clientID}, "soid": {soid}, "response_type": {"code"},
		"redirect_uri": {redirectURI}, "access_type": {"offline"}, "prompt": {"consent"}, "state": {state}}
	base := strings.TrimRight(accountsBase, "/")
	if base == "" {
		base = "https://accounts.zoho.in"
	}
	return base + "/oauth/v2/org/auth?" + q.Encode()
}

// WithAPIBase is a copy of the client that calls another API address (the Test's second try).
func (z *Zoho) WithAPIBase(base string) *Zoho {
	return &Zoho{AccountID: z.AccountID, ClientID: z.ClientID, ClientSecret: z.ClientSecret, RefreshToken: z.RefreshToken,
		APIBase: base, AccountsBase: z.AccountsBase, Client: z.Client}
}

// call sends one API request and decodes the answer into out. A refused token is renewed once.
func (z *Zoho) call(ctx context.Context, method, path string, in, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := z.token(ctx)
		if err != nil {
			return err
		}
		var body io.Reader
		if in != nil {
			b, err := json.Marshal(in)
			if err != nil {
				return err
			}
			body = bytes.NewReader(b)
		}
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(z.APIBase, "/")+path+sep+"account_id="+url.QueryEscape(z.AccountID), body)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Zoho-oauthtoken "+tok)
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := z.client().Do(req)
		if err != nil {
			return fmt.Errorf("zoho: %w", err)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			zohoTokens.Delete(z.tokenKey())
			continue
		}
		if resp.StatusCode >= 300 {
			var e struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(raw, &e)
			return &ZohoError{Status: resp.StatusCode, Code: fmt.Sprint(e.Code), Message: e.Message}
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			return &ZohoError{Status: resp.StatusCode, Code: "unreadable", Message: "Zoho's answer could not be read"}
		}
		return nil
	}
	return &ZohoError{Status: http.StatusUnauthorized, Code: "oauth", Message: "Zoho refused the access token"}
}

// rupees writes paise as Zoho's decimal rupees (12345 → 123.45).
func rupees(paise int64) json.Number {
	return json.Number(fmt.Sprintf("%d.%02d", paise/100, paise%100))
}

// rupeesPattern is a decimal rupee amount as Zoho writes it.
var rupeesPattern = regexp.MustCompile(`^\d{1,9}(\.\d{1,2})?$`)

// paiseOf reads Zoho's decimal rupees ("123.45", 123.45) as paise; ok is false when unreadable.
func paiseOf(v any) (int64, bool) {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case float64:
		s = strconv.FormatFloat(x, 'f', 2, 64)
	case json.Number:
		s = x.String()
	default:
		return 0, false
	}
	s = strings.TrimSpace(s)
	if !rupeesPattern.MatchString(s) {
		return 0, false
	}
	whole, frac, _ := strings.Cut(s, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*100 + f, true
}

// CreateSession starts a payment session (valid 15 minutes) for amountPaise with our reference.
func (z *Zoho) CreateSession(ctx context.Context, amountPaise int64, reference, invoice, description string) (string, error) {
	var out struct {
		Session struct {
			ID string `json:"payments_session_id"`
		} `json:"payments_session"`
	}
	in := map[string]any{"amount": rupees(amountPaise), "currency": "INR", "description": truncate(description, 500),
		"invoice_number": truncate(invoice, 50), "reference_number": truncate(reference, 50), "expires_in": 900}
	if err := z.call(ctx, http.MethodPost, "/paymentsessions", in, &out); err != nil {
		return "", err
	}
	if out.Session.ID == "" {
		return "", &ZohoError{Status: 200, Code: "no_session", Message: "Zoho gave no session id"}
	}
	return out.Session.ID, nil
}

// Payment reads one payment back from Zoho (the only proof a payment counts).
func (z *Zoho) Payment(ctx context.Context, id string) (ZohoPayment, error) {
	var out struct {
		Payment map[string]any `json:"payment"`
	}
	if err := z.call(ctx, http.MethodGet, "/payments/"+url.PathEscape(id), nil, &out); err != nil {
		return ZohoPayment{}, err
	}
	return zohoPaymentOf(out.Payment)
}

// zohoPaymentOf reads Zoho's payment object (from the API or a webhook).
func zohoPaymentOf(m map[string]any) (ZohoPayment, error) {
	p := ZohoPayment{}
	p.ID, _ = m["payment_id"].(string)
	p.Status, _ = m["status"].(string)
	p.SessionID, _ = m["payments_session_id"].(string)
	p.Reference, _ = m["reference_number"].(string)
	if pm, ok := m["payment_method"].(map[string]any); ok {
		p.Method, _ = pm["type"].(string)
	}
	var ok bool
	if p.AmountPaise, ok = paiseOf(m["amount"]); !ok || p.ID == "" {
		return p, &ZohoError{Status: 200, Code: "unreadable", Message: "Zoho's payment has no id or amount"}
	}
	p.RefundedPaise, _ = paiseOf(m["amount_refunded"])
	return p, nil
}

// Refund returns amountPaise of a payment and gives Zoho's refund id.
func (z *Zoho) Refund(ctx context.Context, paymentID string, amountPaise int64, receipt string) (string, error) {
	var out struct {
		Refund struct {
			ID string `json:"refund_id"`
		} `json:"refund"`
	}
	in := map[string]any{"amount": rupees(amountPaise), "reason": "requested_by_customer", "type": "initiated_by_merchant",
		"description": "HyperLocall refund " + receipt, "meta_data": []map[string]string{{"key": "receipt", "value": truncate(receipt, 500)}}}
	if err := z.call(ctx, http.MethodPost, "/payments/"+url.PathEscape(paymentID)+"/refunds", in, &out); err != nil {
		return "", err
	}
	return out.Refund.ID, nil
}

// FindRefund reports whether an earlier try already refunded the payment. Zoho has no search by our
// receipt, so it reads the payment's refunded amount: any refund there means the earlier try went
// through (HyperLocall refunds a Zoho payment once, for the amount due).
func (z *Zoho) FindRefund(ctx context.Context, paymentID, receipt string) (string, bool, error) {
	p, err := z.Payment(ctx, paymentID)
	if err != nil {
		return "", false, err
	}
	if p.RefundedPaise > 0 || p.Status == "refunded" || p.Status == "partially_refunded" {
		return "zoho-refund:" + receipt, true, nil
	}
	return "", false, nil
}

// CreateOrder is not used for Zoho (sessions are made when the pay page opens).
func (z *Zoho) CreateOrder(ctx context.Context, amountPaise int64, receipt string) (string, error) {
	return "", errors.New("zoho uses payment sessions")
}

// Check signs in and reads one page of payments (the Connections switchboard's Test button).
func (z *Zoho) Check(ctx context.Context) error {
	return z.call(ctx, http.MethodGet, "/payments?per_page=1", nil, nil)
}

// truncate cuts s to at most n bytes on a rune boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// utf8RuneStart reports whether b starts a UTF-8 character.
func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// VerifyZohoWebhook checks the X-Zoho-Webhook-Signature header ("t=<ms>,v=<hex>"): HMAC-SHA256 of
// "<t>.<raw body>" with the webhook signing key, sent within maxAge of now.
func VerifyZohoWebhook(key string, body []byte, header string, now time.Time, maxAge time.Duration) bool {
	if key == "" || header == "" {
		return false
	}
	var t, v string
	for _, part := range strings.Split(header, ",") {
		k, val, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch strings.ToLower(k) {
		case "t":
			t = val
		case "v":
			v = strings.TrimSpace(val)
		}
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil || v == "" {
		return false
	}
	// Zoho's example time has 13 digits (milliseconds); a 10-digit time is read as seconds.
	at := time.UnixMilli(n)
	if len(t) <= 10 {
		at = time.Unix(n, 0)
	}
	if d := now.Sub(at); d > maxAge || d < -maxAge {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(t + "."))
	mac.Write(body)
	sum := mac.Sum(nil)
	// Zoho does not say how the signature is written: accept hex or base64 (standard or URL-safe).
	for _, want := range []string{hex.EncodeToString(sum), base64.StdEncoding.EncodeToString(sum),
		base64.RawStdEncoding.EncodeToString(sum), base64.URLEncoding.EncodeToString(sum), base64.RawURLEncoding.EncodeToString(sum)} {
		got := v
		if want == hex.EncodeToString(sum) {
			got = strings.ToLower(v)
		}
		if hmac.Equal([]byte(want), []byte(got)) {
			return true
		}
	}
	return false
}

// ZohoGateway reads the Zoho settings on every call.
type ZohoGateway struct {
	Settings *settings.Store
	// Client is the HTTP client (tests point it at a local server through the address settings).
	Client *http.Client
}

// Mode is off, fake, sandbox or live (fake never in production).
func (g ZohoGateway) Mode() string {
	if g.Settings == nil {
		return "off"
	}
	m := g.Settings.Text(ZohoMode)
	if m == "fake" && g.Settings.IsProduction() {
		return "off"
	}
	return m
}

// Ready reports whether customers can be offered Zoho now.
func (g ZohoGateway) Ready() bool {
	switch g.Mode() {
	case "fake":
		return true
	case "sandbox", "live":
		return len(zohoMissing(g.Settings.Text)) == 0
	}
	return false
}

// Missing names the keys still needed (for the Connections switchboard).
func (g ZohoGateway) Missing() []string { return zohoMissing(g.Settings.Text) }

// API returns the client for the current keys (nil when Zoho is off or in the fake mode).
func (g ZohoGateway) API() *Zoho {
	if m := g.Mode(); m != "sandbox" && m != "live" {
		return nil
	}
	return &Zoho{AccountID: g.Settings.Text(ZohoAccountID), ClientID: g.Settings.Text(ZohoClientID), ClientSecret: g.Settings.Secret(ZohoClientSecret),
		RefreshToken: g.Settings.Secret(ZohoRefreshToken), APIBase: g.Settings.Text(ZohoAPIBase), AccountsBase: g.Settings.Text(ZohoAccountsBase), Client: g.Client}
}

// Refund implements settle.RefundGateway for Zoho payments.
func (g ZohoGateway) Refund(ctx context.Context, paymentID string, amountPaise int64, receipt string) (string, error) {
	if g.Mode() == "fake" {
		return "fake-zoho-refund:" + receipt, nil
	}
	z := g.API()
	if z == nil {
		return "", errors.New("zoho payments is off")
	}
	return z.Refund(ctx, paymentID, amountPaise, receipt)
}

// FindRefund implements settle.RefundGateway for Zoho payments.
func (g ZohoGateway) FindRefund(ctx context.Context, paymentID, receipt string) (string, bool, error) {
	if g.Mode() == "fake" {
		return "", false, nil
	}
	z := g.API()
	if z == nil {
		return "", false, errors.New("zoho payments is off")
	}
	return z.FindRefund(ctx, paymentID, receipt)
}
