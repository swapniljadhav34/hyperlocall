// Package telegram sends login codes and notifications through the HyperLocall Telegram bot
// (owner decision, Dec 2026: no SMS; Telegram for every code and note, WhatsApp optional).
//
// How a phone gets linked to a Telegram chat:
//
//  1. The app asks for a code. The answer carries a one-time link t.me/<bot>?start=<token>; the
//     token remembers the phone and what the code is for.
//  2. The person opens the link. The bot answers with a "Share my number" button.
//  3. The person taps it. Telegram sends us their own, already verified number. The link is saved only
//     when the shared contact belongs to the person who sent it (contact.user_id == from.id), so
//     nobody can link someone else's number by forwarding a contact card.
//  4. If the shared number is the one typed in the app, the code is sent at once (OnLinked).
//
// From then on codes and notes go straight to that chat. "/stop" in the bot removes the link.
//
// Modes (setting telegram.mode): off; webhook (Telegram calls PUBLIC_BASE_URL/v1/webhooks/telegram,
// which needs public https, for example a Cloudflare Tunnel); polling (this server asks Telegram for
// new messages: no public address needed, run it on one server only); fake (tests: every phone counts
// as linked and codes are kept in memory; production refuses it).
package telegram

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/db"
	"hyperlocall/internal/settings"
)

// Modes of the bot.
const (
	ModeOff     = "off"
	ModeWebhook = "webhook"
	ModePolling = "polling"
	ModeFake    = "fake"
)

// WebhookPath is where Telegram sends updates in webhook mode.
const WebhookPath = "/v1/webhooks/telegram"

// secretPattern is what Telegram accepts as a webhook secret token.
var secretPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,256}$`)

// init registers the Telegram settings and their checks.
func init() {
	g := "Telegram"
	settings.Register(
		settings.Def{Key: "telegram.mode", Group: g, Kind: settings.KindChoice, Default: ModeOff,
			Options: []string{ModeOff, ModeWebhook, ModePolling, ModeFake}, NotInProduction: []string{ModeFake},
			Label: "Telegram bot",
			Help: "webhook: Telegram calls this server at its public https address (for example through a Cloudflare Tunnel). " +
				"polling: this server asks Telegram for new messages; no public address needed; use it on one server only. " +
				"fake: tests only."},
		settings.Def{Key: "telegram.bot_token", Group: g, Kind: settings.KindSecret, Label: "Bot token",
			Help: "From @BotFather in Telegram: /newbot, then copy the token (like 123456789:AA...)."},
		settings.Def{Key: "telegram.bot_username", Group: g, Kind: settings.KindText, Default: "",
			Pattern: `^([A-Za-z][A-Za-z0-9_]{1,29}[Bb][Oo][Tt])?$`, PatternHelp: "the bot's username without @, ending in bot",
			Label: "Bot username", Help: "For example HyperLocallBot. People open t.me/<username> to get their codes."},
		settings.Def{Key: "telegram.webhook_secret", Group: g, Kind: settings.KindSecret, Label: "Webhook secret",
			Help: "16 to 256 letters, digits, _ or -. Telegram sends it with every message, so nobody else can post to the webhook. Example: openssl rand -hex 24"},
	)
	settings.RegisterCheck(func(get settings.Getter, production bool) []string {
		mode := get("telegram.mode")
		if mode != ModeWebhook && mode != ModePolling {
			return nil
		}
		var p []string
		if get("telegram.bot_token") == "" || get("telegram.bot_username") == "" {
			p = append(p, "Telegram needs the bot token and the bot username")
		}
		if mode == ModeWebhook && !secretPattern.MatchString(get("telegram.webhook_secret")) {
			p = append(p, "Telegram webhook mode needs a webhook secret of 16 to 256 letters, digits, _ or -")
		}
		return p
	})
}

// ErrNotLinked means the phone has no Telegram chat (or the person blocked the bot).
var ErrNotLinked = auth.ErrTelegramNotLinked

// Bot is the HyperLocall Telegram bot.
type Bot struct {
	// Pool holds telegram_links.
	Pool *pgxpool.Pool
	// Settings holds the mode, token, username and webhook secret.
	Settings *settings.Store
	// Cache keeps one-time link tokens (15 minutes).
	Cache cache.Cache
	// PublicBaseURL is the API's public https address (the webhook is registered under it).
	PublicBaseURL string
	// OnLinked runs after a phone is linked through a link token from the app: it sends the code the
	// person asked for (purpose is what the code is for). Set by the app.
	OnLinked func(ctx context.Context, phone, purpose string)
	// Fake receives codes in fake mode (tests and staging).
	Fake *auth.FakeSMS
	// Client is the HTTP client (40 s timeout when nil, longer than a 25 s long poll).
	Client *http.Client
	// BaseURL replaces https://api.telegram.org in tests.
	BaseURL string

	mu        sync.Mutex
	fakeNotes []string
	hookKey   string // hash of the webhook address, secret and token last registered by this process
}

// Mode returns the current mode.
func (b *Bot) Mode() string {
	if b == nil || b.Settings == nil {
		return ModeOff
	}
	return b.Settings.Text("telegram.mode")
}

// Ready reports whether the bot can send codes and notes right now.
func (b *Bot) Ready() bool {
	switch b.Mode() {
	case ModeFake:
		return !b.Settings.IsProduction()
	case ModeWebhook, ModePolling:
		return b.Settings.Secret("telegram.bot_token") != "" && b.Settings.Text("telegram.bot_username") != ""
	}
	return false
}

// FakeNotes returns the notes "sent" in fake mode ("<phone>:<title>").
func (b *Bot) FakeNotes() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.fakeNotes...)
}

// ---------------------------------------------------------------- links

// chatFor returns the chat linked to a phone.
func (b *Bot) chatFor(ctx context.Context, phone string) (int64, error) {
	var chat int64
	err := b.Pool.QueryRow(ctx, `SELECT chat_id FROM telegram_links WHERE phone = $1`, phone).Scan(&chat)
	if db.IsNoRows(err) {
		return 0, ErrNotLinked
	}
	return chat, err
}

// Linked reports whether a phone has a Telegram chat (always true in fake mode).
func (b *Bot) Linked(ctx context.Context, phone string) (bool, error) {
	if b.Mode() == ModeFake {
		return true, nil
	}
	_, err := b.chatFor(ctx, phone)
	if errors.Is(err, ErrNotLinked) {
		return false, nil
	}
	return err == nil, err
}

// linkTTL is how long a link from the app works.
const linkTTL = 15 * time.Minute

// pending is what a link token remembers.
type pending struct {
	Phone   string `json:"phone"`
	Purpose string `json:"purpose"`
}

// LinkURL returns a one-time t.me link that opens the bot for this phone and purpose.
func (b *Bot) LinkURL(ctx context.Context, phone, purpose string) (string, error) {
	user := b.Settings.Text("telegram.bot_username")
	if b.Mode() == ModeFake && user == "" {
		user = "HyperLocallTestBot"
	}
	if user == "" {
		return "", errors.New("telegram bot username is not set")
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw) // 32 characters: Telegram allows up to 64 of A-Z a-z 0-9 _ -
	val, _ := json.Marshal(pending{Phone: phone, Purpose: purpose})
	if err := b.Cache.Set(ctx, "tg-link:"+token, val, linkTTL); err != nil {
		return "", err
	}
	return "https://t.me/" + user + "?start=" + token, nil
}

// link saves phone → chat, replacing any older row for this phone or this Telegram account.
func (b *Bot) link(ctx context.Context, phone string, chat, userID int64) error {
	_, err := b.Pool.Exec(ctx, `WITH gone AS (DELETE FROM telegram_links WHERE telegram_user_id = $3 AND phone <> $1)
		INSERT INTO telegram_links (phone, chat_id, telegram_user_id) VALUES ($1, $2, $3)
		ON CONFLICT (phone) DO UPDATE SET chat_id = EXCLUDED.chat_id, telegram_user_id = EXCLUDED.telegram_user_id, linked_at = now()`,
		phone, chat, userID)
	return err
}

// unlinkChat removes every link of a chat (the person sent /stop or blocked the bot).
func (b *Bot) unlinkChat(ctx context.Context, chat int64) {
	if _, err := b.Pool.Exec(ctx, `DELETE FROM telegram_links WHERE chat_id = $1`, chat); err != nil {
		slog.WarnContext(ctx, "telegram unlink failed", "err", err)
	}
}

// ---------------------------------------------------------------- sending

// SendCode sends a login code to the phone's chat. It returns ErrNotLinked when there is none.
func (b *Bot) SendCode(ctx context.Context, phone, code string) error {
	if b.Mode() == ModeFake {
		if b.Settings.IsProduction() || b.Fake == nil {
			return errors.New("fake Telegram is not allowed here")
		}
		b.Fake.Put(phone, code, "telegram")
		return nil
	}
	minutes := b.Settings.Int("login.otp_valid_minutes")
	text := fmt.Sprintf("%s is your HyperLocall code. It works for %d minutes.\n\nNever share it. HyperLocall staff will never ask for it.", code, minutes)
	_, err := b.sendTo(ctx, phone, text, nil)
	return err
}

// SendNote sends a notification (title and body) to the phone's chat and returns the message id.
func (b *Bot) SendNote(ctx context.Context, phone, title, body string) (string, error) {
	if b.Mode() == ModeFake {
		if b.Settings.IsProduction() {
			return "", errors.New("fake Telegram is not allowed here")
		}
		b.mu.Lock()
		b.fakeNotes = append(b.fakeNotes, phone+":"+title)
		b.mu.Unlock()
		return "fake." + strconv.FormatInt(time.Now().UnixNano(), 36), nil
	}
	text := title
	if body != "" {
		text += "\n" + body
	}
	return b.sendTo(ctx, phone, text, nil)
}

// sendTo sends text to the chat linked to phone. A chat that blocked the bot is unlinked.
func (b *Bot) sendTo(ctx context.Context, phone, text string, markup any) (string, error) {
	if !b.Ready() {
		return "", errors.New("telegram is off")
	}
	chat, err := b.chatFor(ctx, phone)
	if err != nil {
		return "", err
	}
	id, err := b.send(ctx, chat, text, markup)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusForbidden {
		b.unlinkChat(ctx, chat) // blocked the bot or deleted the account: stop trying
		return "", ErrNotLinked
	}
	if err == nil {
		_, _ = b.Pool.Exec(ctx, `UPDATE telegram_links SET last_sent_at = now() WHERE phone = $1`, phone)
	}
	return id, err
}

// send posts one message to a chat. Codes are sent with protect_content (no forwarding or saving).
func (b *Bot) send(ctx context.Context, chat int64, text string, markup any) (string, error) {
	req := map[string]any{"chat_id": chat, "text": trim(text, 4000), "protect_content": true}
	if markup != nil {
		req["reply_markup"] = markup
	}
	var out struct {
		MessageID int64 `json:"message_id"`
	}
	if err := b.call(ctx, "sendMessage", req, &out); err != nil {
		return "", err
	}
	return strconv.FormatInt(out.MessageID, 10), nil
}

// APIError is an error answer from the Bot API.
type APIError struct {
	Code        int
	Description string
	RetryAfter  int
}

// Error implements error.
func (e *APIError) Error() string {
	return fmt.Sprintf("telegram answered %d: %s", e.Code, e.Description)
}

// call sends one Bot API method and decodes its result. The token never appears in errors or logs.
func (b *Bot) call(ctx context.Context, method string, in, out any) error {
	token := b.Settings.Secret("telegram.bot_token")
	if token == "" {
		return errors.New("telegram bot token is not set")
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	base := strings.TrimRight(b.BaseURL, "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram request could not be built")
	}
	req.Header.Set("Content-Type", "application/json")
	client := b.Client
	if client == nil {
		client = &http.Client{Timeout: 40 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		// url.Error includes the URL, which holds the token: never pass it on.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("telegram could not be reached")
	}
	defer resp.Body.Close()
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&env); err != nil {
		return fmt.Errorf("telegram answered %d with an unreadable body", resp.StatusCode)
	}
	if !env.OK {
		code := env.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		return &APIError{Code: code, Description: trim(env.Description, 200), RetryAfter: env.Parameters.RetryAfter}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(env.Result, out)
}

// ---------------------------------------------------------------- updates

// Update is the part of a Telegram update the bot reads.
type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
}

// Message is an incoming private message.
type Message struct {
	From *struct {
		ID    int64 `json:"id"`
		IsBot bool  `json:"is_bot"`
	} `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Text    string `json:"text"`
	Contact *struct {
		PhoneNumber string `json:"phone_number"`
		UserID      int64  `json:"user_id"`
	} `json:"contact"`
}

// shareKeyboard is the reply keyboard with the "Share my number" button.
var shareKeyboard = map[string]any{
	"keyboard":          [][]map[string]any{{{"text": "📱 Share my number", "request_contact": true}}},
	"resize_keyboard":   true,
	"one_time_keyboard": true,
}

// noKeyboard removes the reply keyboard.
var noKeyboard = map[string]any{"remove_keyboard": true}

// Handle acts on one update. Errors are logged, never returned to Telegram (it would resend).
func (b *Bot) Handle(ctx context.Context, u Update) {
	m := u.Message
	if m == nil || m.From == nil || m.From.IsBot || m.Chat.Type != "private" {
		return
	}
	reply := func(text string, markup any) {
		if _, err := b.send(ctx, m.Chat.ID, text, markup); err != nil {
			slog.WarnContext(ctx, "telegram reply failed", "err", err)
		}
	}
	switch {
	case m.Contact != nil:
		b.onContact(ctx, m, reply)
	case m.Text == "/stop":
		b.unlinkChat(ctx, m.Chat.ID)
		reply("Done. HyperLocall will not send you codes or updates here any more. To sign in again, open the app and ask for a code.", noKeyboard)
	case m.Text == "/start" || strings.HasPrefix(m.Text, "/start "):
		token := strings.TrimSpace(strings.TrimPrefix(m.Text, "/start"))
		if token != "" && len(token) <= 64 {
			if raw, err := b.Cache.Get(ctx, "tg-link:"+token); err == nil {
				_ = b.Cache.Delete(ctx, "tg-link:"+token)
				var want pending
				_ = json.Unmarshal(raw, &want)
				// Already linked to this very number: the code is in the chat already.
				var linked bool
				_ = b.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telegram_links WHERE chat_id = $1 AND phone = $2)`, m.Chat.ID, want.Phone).Scan(&linked)
				if linked {
					reply("You are connected. Your HyperLocall code is in the message above: type it in the app.", noKeyboard)
					return
				}
				// Remember which token this chat opened; the contact that follows completes it.
				_ = b.Cache.Set(ctx, "tg-chat:"+strconv.FormatInt(m.Chat.ID, 10), raw, linkTTL)
			}
		}
		reply("Welcome to HyperLocall.\n\nTap \"Share my number\" below to get your login code here. "+
			"We use your number only to send your codes and order updates.", shareKeyboard)
	default:
		reply("To get your HyperLocall code, open the app, type your number and tap \"Open Telegram\". "+
			"Or tap \"Share my number\" below to connect this chat.", shareKeyboard)
	}
}

// onContact links the shared number when it is the sender's own, then sends a waiting code.
func (b *Bot) onContact(ctx context.Context, m *Message, reply func(string, any)) {
	if m.Contact.UserID == 0 || m.Contact.UserID != m.From.ID {
		reply("Please share your own number with the \"Share my number\" button below.", shareKeyboard)
		return
	}
	phone, ok := auth.NormalizePhone(m.Contact.PhoneNumber)
	if !ok {
		reply("HyperLocall works with Indian mobile numbers only (+91).", noKeyboard)
		return
	}
	if err := b.link(ctx, phone, m.Chat.ID, m.From.ID); err != nil {
		slog.ErrorContext(ctx, "telegram link could not be saved", "err", err)
		reply("Sorry, something went wrong. Please try again in a minute.", shareKeyboard)
		return
	}
	chatKey := "tg-chat:" + strconv.FormatInt(m.Chat.ID, 10)
	var want pending
	if raw, err := b.Cache.Get(ctx, chatKey); err == nil {
		_ = json.Unmarshal(raw, &want)
		_ = b.Cache.Delete(ctx, chatKey)
	}
	switch {
	case want.Phone == "":
		reply("Connected. Your HyperLocall codes and order updates will come to this chat.", noKeyboard)
	case want.Phone != phone:
		reply(fmt.Sprintf("Connected %s to this chat. But the app asked for a code for %s, which is not this Telegram account's number. "+
			"Open the app and type %s to sign in with this account.", auth.MaskPhone(phone), auth.MaskPhone(want.Phone), auth.MaskPhone(phone)), noKeyboard)
	default:
		reply("Connected. Your code is on its way.", noKeyboard)
		if b.OnLinked != nil {
			b.OnLinked(ctx, phone, want.Purpose)
		}
	}
}

// Routes registers the webhook.
func (b *Bot) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/webhooks/telegram", b.webhook)
}

// webhook receives updates from Telegram: POST /v1/webhooks/telegram with Telegram's secret token
// header (set when the webhook is registered). Anything else is refused.
func (b *Bot) webhook(w http.ResponseWriter, r *http.Request) {
	secret := b.Settings.Secret("telegram.webhook_secret")
	got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if b.Mode() != ModeWebhook || secret == "" || subtle.ConstantTimeCompare([]byte(got), []byte(secret)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var u Update
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&u); err != nil {
		w.WriteHeader(http.StatusOK) // never make Telegram resend a message we cannot read
		return
	}
	b.Handle(r.Context(), u)
	w.WriteHeader(http.StatusOK)
}

// ---------------------------------------------------------------- background loop

// Run keeps the bot connected until ctx ends: in polling mode it reads updates; in webhook mode it
// registers the webhook (again whenever the address, secret or token changes).
func (b *Bot) Run(ctx context.Context) {
	var offset int64
	for ctx.Err() == nil {
		mode := b.Mode()
		if !b.Ready() || (mode != ModePolling && mode != ModeWebhook) {
			sleep(ctx, 15*time.Second)
			continue
		}
		if mode == ModeWebhook {
			if err := b.ensureWebhook(ctx); err != nil {
				slog.WarnContext(ctx, "telegram webhook could not be registered", "err", err)
			}
			sleep(ctx, time.Minute)
			continue
		}
		b.mu.Lock()
		b.hookKey = "" // a later switch back to webhook mode registers again
		b.mu.Unlock()
		var updates []Update
		err := b.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"message"}}, &updates)
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Code == http.StatusConflict {
			// A webhook is still registered: polling and webhooks cannot run together.
			_ = b.call(ctx, "deleteWebhook", map[string]any{"drop_pending_updates": false}, nil)
			continue
		}
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "telegram polling failed", "err", err)
			}
			sleep(ctx, 5*time.Second)
			continue
		}
		for _, u := range updates {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			b.Handle(ctx, u)
		}
	}
}

// ensureWebhook registers PUBLIC_BASE_URL/v1/webhooks/telegram with the secret, once per change.
func (b *Bot) ensureWebhook(ctx context.Context) error {
	url := strings.TrimRight(b.PublicBaseURL, "/") + WebhookPath
	if !strings.HasPrefix(url, "https://") {
		return errors.New("webhook mode needs PUBLIC_BASE_URL to be https (use polling locally)")
	}
	sum := sha256.Sum256([]byte(url + "|" + b.Settings.Secret("telegram.webhook_secret") + "|" + b.Settings.Secret("telegram.bot_token")))
	key := base64.RawStdEncoding.EncodeToString(sum[:])
	b.mu.Lock()
	same := b.hookKey == key
	b.mu.Unlock()
	if same {
		return nil
	}
	err := b.call(ctx, "setWebhook", map[string]any{"url": url, "secret_token": b.Settings.Secret("telegram.webhook_secret"),
		"allowed_updates": []string{"message"}, "max_connections": 20}, nil)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.hookKey = key
	b.mu.Unlock()
	slog.InfoContext(ctx, "telegram webhook registered", "url", url)
	return nil
}

// sleep waits d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// trim shortens text to at most n characters.
func trim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// Check asks Telegram who the bot is and compares the username with the setting (the console
// switchboard's Test button). It also reports the webhook state in webhook mode.
func (b *Bot) Check(ctx context.Context) (string, error) {
	if b.Mode() == ModeFake {
		return "fake mode: codes are kept in the server, nothing is sent", nil
	}
	var me struct {
		Username string `json:"username"`
	}
	if err := b.call(ctx, "getMe", map[string]any{}, &me); err != nil {
		return "", err
	}
	want := strings.TrimPrefix(b.Settings.Text("telegram.bot_username"), "@")
	if !strings.EqualFold(me.Username, want) {
		return "", fmt.Errorf("the token belongs to @%s but the username setting says @%s", me.Username, want)
	}
	msg := "connected as @" + me.Username
	if b.Mode() == ModeWebhook {
		var info struct {
			URL       string `json:"url"`
			LastError string `json:"last_error_message"`
			Pending   int    `json:"pending_update_count"`
		}
		if err := b.call(ctx, "getWebhookInfo", map[string]any{}, &info); err == nil {
			switch {
			case info.URL == "":
				msg += "; webhook not registered yet (the server registers it within a minute; it needs an https public address)"
			case info.LastError != "":
				msg += "; webhook error: " + info.LastError
			default:
				msg += "; webhook working"
			}
		}
	}
	return msg, nil
}
