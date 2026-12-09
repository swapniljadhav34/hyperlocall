package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"hyperlocall/internal/settings"
)

// ErrCardsNotSetUp is returned when live card payments are asked for without Razorpay keys.
var ErrCardsNotSetUp = errors.New("card payments are not set up (Razorpay keys missing)")

// SettingsGateway is the card gateway the server uses. It reads the payments mode on every call: the
// pretend gateway in the fake mode (tests and staging; production refuses that mode), Razorpay's API
// with the keys from the console in the live mode.
type SettingsGateway struct {
	// Settings holds the payments mode and the Razorpay keys (the secret is sealed at rest).
	Settings *settings.Store
	// BaseURL is Razorpay's API address (tests point it at a local server).
	BaseURL string
	// Client is the HTTP client (a 15-second timeout when nil).
	Client *http.Client
}

// pick returns the gateway for the current mode.
func (g SettingsGateway) pick() (Gateway, error) {
	if g.Settings.Text("payments.provider") != "live" {
		return FakeGateway{}, nil
	}
	keyID, secret := g.Settings.Text("payments.razorpay_key_id"), g.Settings.Secret("payments.razorpay_key_secret")
	if keyID == "" || secret == "" {
		return nil, ErrCardsNotSetUp
	}
	return Razorpay{KeyID: keyID, KeySecret: secret, BaseURL: g.BaseURL, Client: g.Client}, nil
}

// CreateOrder implements Gateway.
func (g SettingsGateway) CreateOrder(ctx context.Context, amountPaise int64, receipt string) (string, error) {
	gw, err := g.pick()
	if err != nil {
		return "", err
	}
	return gw.CreateOrder(ctx, amountPaise, receipt)
}

// Refund implements Gateway.
func (g SettingsGateway) Refund(ctx context.Context, paymentID string, amountPaise int64, receipt string) (string, error) {
	gw, err := g.pick()
	if err != nil {
		return "", err
	}
	return gw.Refund(ctx, paymentID, amountPaise, receipt)
}

// FindRefund implements Gateway.
func (g SettingsGateway) FindRefund(ctx context.Context, paymentID, receipt string) (string, bool, error) {
	gw, err := g.pick()
	if err != nil {
		return "", false, err
	}
	return gw.FindRefund(ctx, paymentID, receipt)
}

// Razorpay calls Razorpay's REST API (orders and refunds) with the key id and secret.
type Razorpay struct {
	// KeyID and KeySecret are the API keys (Basic authentication).
	KeyID, KeySecret string
	// BaseURL is the API address; empty means https://api.razorpay.com.
	BaseURL string
	// Client is the HTTP client (a 15-second timeout when nil).
	Client *http.Client
}

// paymentIDPattern is the shape of a Razorpay payment id; anything else never reaches a URL.
var paymentIDPattern = regexp.MustCompile(`^pay_[A-Za-z0-9]{6,40}$`)

// call sends one request and decodes the JSON answer into out. Razorpay's error text is kept short and
// never contains our keys.
func (r Razorpay) call(ctx context.Context, method, path string, body, out any) error {
	base := strings.TrimRight(r.BaseURL, "/")
	if base == "" {
		base = "https://api.razorpay.com"
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return err
	}
	req.SetBasicAuth(r.KeyID, r.KeySecret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("razorpay: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Description string `json:"description"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := e.Error.Description
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return fmt.Errorf("razorpay answered %d: %s", resp.StatusCode, msg)
	}
	return json.Unmarshal(raw, out)
}

// CreateOrder implements Gateway: POST /v1/orders with the server's amount.
func (r Razorpay) CreateOrder(ctx context.Context, amountPaise int64, receipt string) (string, error) {
	if amountPaise <= 0 || len(receipt) > 40 {
		return "", errors.New("bad amount or receipt")
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := r.call(ctx, http.MethodPost, "/v1/orders", map[string]any{"amount": amountPaise, "currency": "INR", "receipt": receipt}, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("razorpay gave no order id")
	}
	return out.ID, nil
}

// Refund implements Gateway: POST /v1/payments/{id}/refund with our receipt.
func (r Razorpay) Refund(ctx context.Context, paymentID string, amountPaise int64, receipt string) (string, error) {
	if !paymentIDPattern.MatchString(paymentID) || amountPaise <= 0 || len(receipt) > 40 {
		return "", errors.New("bad payment id, amount or receipt")
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := r.call(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(paymentID)+"/refund", map[string]any{"amount": amountPaise, "receipt": receipt}, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("razorpay gave no refund id")
	}
	return out.ID, nil
}

// FindRefund implements Gateway: GET /v1/payments/{id}/refunds and look for our receipt.
func (r Razorpay) FindRefund(ctx context.Context, paymentID, receipt string) (string, bool, error) {
	if !paymentIDPattern.MatchString(paymentID) {
		return "", false, errors.New("bad payment id")
	}
	var out struct {
		Items []struct {
			ID      string `json:"id"`
			Receipt string `json:"receipt"`
		} `json:"items"`
	}
	if err := r.call(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(paymentID)+"/refunds?count=100", nil, &out); err != nil {
		return "", false, err
	}
	for _, it := range out.Items {
		if it.Receipt == receipt && it.ID != "" {
			return it.ID, true, nil
		}
	}
	return "", false, nil
}
