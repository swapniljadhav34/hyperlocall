package integrations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/payments"
	"hyperlocall/internal/settings"
)

// "Connect with Zoho" (Zoho's org OAuth flow). The owner presses Connect in the console; the server
// makes a one-time state and gives back Zoho's sign-in address; the owner allows access in Zoho;
// Zoho sends the browser to zohoCallbackPath with ?code=...&state=...; the server swaps the code
// (it lasts one minute) for a refresh token at once and saves it sealed. The state ties the answer
// to the owner who started it and is used once, within 10 minutes.

// zohoCallbackPath is the return address to give Zoho as the client's Authorized Redirect URI.
const zohoCallbackPath = "/v1/connections/zoho/callback"

const zohoStateTTL = 10 * time.Minute

type zohoState struct {
	who     auth.Principal
	ip      string
	mode    string
	expires time.Time
}

// zohoStart begins a Connect: POST /v1/admin/connections/zoho/start (owner), body {"mode": "sandbox"
// or "live"} (empty: the saved mode when it is one of those, else sandbox) → {"url": "..."}.
// Zoho may still be off: it can only be switched on once the refresh token exists, which this makes.
func (b *Board) zohoStart(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in struct {
		Mode string `json:"mode"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	mode := in.Mode
	if mode == "" {
		mode = b.Zoho.Mode()
		if mode != "live" {
			mode = "sandbox"
		}
	}
	if mode != "sandbox" && mode != "live" {
		httpx.WriteError(w, r, httpx.BadRequest("zoho_mode", "mode must be sandbox or live"))
		return
	}
	if m := b.missing(payments.ZohoAccountID, payments.ZohoClientID, payments.ZohoClientSecret); len(m) > 0 {
		httpx.WriteError(w, r, httpx.Unprocessable("zoho_client_missing", "Save the Zoho account ID, client ID and client secret first."))
		return
	}
	if !strings.HasPrefix(b.PublicBaseURL, "https://") {
		httpx.WriteError(w, r, httpx.Unprocessable("no_public_address",
			"Zoho can only send the answer to an https address: set PUBLIC_BASE_URL (the Cloudflare Tunnel) first, or paste a Self Client code instead."))
		return
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	state := hex.EncodeToString(raw)
	now := time.Now()
	b.mu.Lock()
	if b.zohoStates == nil {
		b.zohoStates = map[string]zohoState{}
	}
	for k, v := range b.zohoStates { // forget old ones
		if now.After(v.expires) {
			delete(b.zohoStates, k)
		}
	}
	b.zohoStates[state] = zohoState{who: p, ip: httpx.ClientIP(r, b.TrustProxy), mode: mode, expires: now.Add(zohoStateTTL)}
	b.mu.Unlock()
	u := payments.ZohoAuthURL(b.get(payments.ZohoAccountsBase), b.get(payments.ZohoClientID), b.get(payments.ZohoAccountID), mode, b.hook(zohoCallbackPath), state)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"url": u, "redirect_uri": b.hook(zohoCallbackPath)})
}

// zohoCallback is where Zoho sends the browser back (public; the one-time state proves who asked).
func (b *Board) zohoCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state, code := q.Get("state"), strings.TrimSpace(q.Get("code"))
	b.mu.Lock()
	st, ok := b.zohoStates[state]
	if ok {
		delete(b.zohoStates, state) // used once
	}
	b.mu.Unlock()
	switch {
	case state == "" || !ok || time.Now().After(st.expires):
		writeZohoResult(w, http.StatusBadRequest, false, "This Connect link is old or was already used. Press Connect in the console again.")
		return
	case q.Get("error") != "":
		writeZohoResult(w, http.StatusOK, false, "Zoho did not give access ("+clip(q.Get("error"), 60)+"). Press Connect again and choose Accept.")
		return
	case code == "" || len(code) > 400:
		writeZohoResult(w, http.StatusBadRequest, false, "Zoho sent no code. Press Connect in the console again.")
		return
	}
	z := &payments.Zoho{ClientID: b.get(payments.ZohoClientID), ClientSecret: b.Settings.Secret(payments.ZohoClientSecret),
		AccountsBase: b.get(payments.ZohoAccountsBase), Client: b.client()}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	token, err := z.ExchangeCode(ctx, code, b.hook(zohoCallbackPath))
	if err != nil {
		slog.WarnContext(r.Context(), "zoho connect: code exchange failed", "err", cleanError(err))
		writeZohoResult(w, http.StatusOK, false, "Zoho did not accept the sign-in: "+cleanError(err)+". Check that the client's redirect address is exactly "+b.hook(zohoCallbackPath)+", then press Connect again.")
		return
	}
	err = db.WithTx(r.Context(), b.Pool, func(tx pgx.Tx) error {
		changed, err := b.Settings.Save(r.Context(), tx, []settings.Change{{Key: payments.ZohoRefreshToken, Value: token}}, st.who.ID)
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: st.who.Actor(), IP: st.ip, Action: "zoho_connect",
			Entity: "platform_settings", Details: map[string]any{"changed": changed, "mode": st.mode, "via": "sign_in"}})
	})
	if err != nil {
		writeZohoResult(w, http.StatusOK, false, "The answer could not be saved: "+clip(err.Error(), 200))
		return
	}
	b.Settings.Invalidate()
	// Switch Zoho on in the connected mode when every other key is there (the save rule refuses it
	// otherwise, and then the console shows what is missing).
	msg := "Zoho Payments (" + st.mode + ") is connected and switched on. Close this tab and press Test on the Connections page."
	if b.Zoho.Mode() != st.mode {
		err = db.WithTx(r.Context(), b.Pool, func(tx pgx.Tx) error {
			changed, err := b.Settings.Save(r.Context(), tx, []settings.Change{{Key: payments.ZohoMode, Value: st.mode}}, st.who.ID)
			if err != nil {
				return err
			}
			return audit.Log(r.Context(), tx, audit.Entry{Actor: st.who.Actor(), IP: st.ip, Action: "zoho_switch_on",
				Entity: "platform_settings", Details: map[string]any{"changed": changed, "mode": st.mode}})
		})
		if err != nil {
			msg = "Zoho Payments is connected, but not switched on yet: " + strings.Join(b.Zoho.Missing(), ", ") +
				" still missing. Save it on the Connections page, then choose " + st.mode + "."
		}
		b.Settings.Invalidate()
	}
	writeZohoResult(w, http.StatusOK, true, msg)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

var zohoResultPage = template.Must(template.New("zoho").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Zoho Payments · HyperLocall</title>
<style>
body{margin:0;font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;background:#f5f4ff;color:#1d1b3a}
header{background:linear-gradient(135deg,#4F52E6,#5558F0);color:#fff;padding:28px 24px;position:relative;overflow:hidden}
header:after{content:"";position:absolute;right:-60px;top:-60px;width:220px;height:220px;border-radius:50%;
background:radial-gradient(circle,rgba(201,190,255,.55),rgba(255,219,253,.25) 55%,transparent 70%)}
h1{margin:0;font-size:20px;position:relative}
.card{max-width:520px;margin:24px auto;background:#fff;border:1px solid #C9BEFF;border-radius:16px;padding:24px;
box-shadow:0 8px 24px rgba(99,103,255,.12)}
.ok{color:#137a3a;font-weight:600}.bad{color:#b3261e;font-weight:600}p{line-height:1.5}
</style></head><body><header><h1>HyperLocall · Zoho Payments</h1></header>
<div class="card"><p class="{{if .OK}}ok{{else}}bad{{end}}">{{if .OK}}Connected{{else}}Not connected{{end}}</p><p>{{.Message}}</p></div>
</body></html>`))

func writeZohoResult(w http.ResponseWriter, status int, ok bool, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = zohoResultPage.Execute(w, struct {
		OK      bool
		Message string
	}{ok, msg})
}
