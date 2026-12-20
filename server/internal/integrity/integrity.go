// Package integrity checks Google Play Integrity verdicts from the pilot app.
//
// Once a day the pilot app asks Google for a signed statement about itself and its phone, using
// a one-time number (nonce) from our server. The server sends that statement back to Google to
// decode it, and only accepts it when Google says:
//   - the app is our real app from Google Play (not a modified copy),
//   - the phone passes Android's integrity checks (not rooted, not an emulator),
//   - it was made just now, for this pilot's nonce, for our app's package name.
//
// A modified app or a rooted phone is how most fake-GPS tools get past location checks.
package integrity

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Verdict is the decision about one check, in plain words for support staff.
type Verdict struct {
	// OK is the strict result used for pilots: the real app on a phone that passes Android's
	// device integrity check.
	OK bool
	// Basic is the lighter result used before sending a login code: the real app from Google Play
	// on a real phone (basic integrity is enough, so a customer with a custom ROM can still sign in;
	// scripts and emulators fail).
	Basic bool
	// Detail says why, in plain words for support staff.
	Detail string
}

// Verifier checks one integrity token. It is an interface so tests can use a fake.
type Verifier interface {
	Verify(ctx context.Context, packageName, token, nonce string) (Verdict, error)
}

// maxAge is how old a statement may be when it reaches us.
const maxAge = 10 * time.Minute

// Google decodes tokens with the Play Integrity API using a service account.
type Google struct {
	clientEmail string
	key         *rsa.PrivateKey
	tokenURI    string
	client      *http.Client
	baseURL     string // empty = Google; tests point this elsewhere

	mu          sync.Mutex
	accessToken string
	expires     time.Time
}

// NewGoogle reads a service-account key file's contents.
func NewGoogle(serviceAccountJSON []byte) (*Google, error) {
	var sa struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal(serviceAccountJSON, &sa); err != nil {
		return nil, fmt.Errorf("read service account: %w", err)
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("read service account key: %w", err)
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return &Google{clientEmail: sa.ClientEmail, key: key, tokenURI: sa.TokenURI, client: &http.Client{Timeout: 15 * time.Second}}, nil
}

// token returns a cached Google access token for the Play Integrity API.
func (g *Google) token(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.accessToken != "" && time.Until(g.expires) > time.Minute {
		return g.accessToken, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": g.clientEmail, "aud": g.tokenURI, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"scope": "https://www.googleapis.com/auth/playintegrity",
	}).SignedString(g.key)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := g.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("google token endpoint returned %d", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tok); err != nil {
		return "", err
	}
	g.accessToken, g.expires = tok.AccessToken, now.Add(time.Duration(tok.ExpiresIn)*time.Second)
	return g.accessToken, nil
}

// payload is the part of Google's decoded statement we check.
type payload struct {
	TokenPayloadExternal struct {
		RequestDetails struct {
			RequestPackageName string `json:"requestPackageName"`
			Nonce              string `json:"nonce"`
			TimestampMillis    string `json:"timestampMillis"`
		} `json:"requestDetails"`
		AppIntegrity struct {
			AppRecognitionVerdict string `json:"appRecognitionVerdict"`
			PackageName           string `json:"packageName"`
		} `json:"appIntegrity"`
		DeviceIntegrity struct {
			DeviceRecognitionVerdict []string `json:"deviceRecognitionVerdict"`
		} `json:"deviceIntegrity"`
	} `json:"tokenPayloadExternal"`
}

// Verify implements Verifier.
func (g *Google) Verify(ctx context.Context, packageName, token, nonce string) (Verdict, error) {
	if packageName == "" || token == "" || len(token) > 20_000 {
		return Verdict{Detail: "no statement from the app"}, nil
	}
	access, err := g.token(ctx)
	if err != nil {
		return Verdict{}, err
	}
	base := g.baseURL
	if base == "" {
		base = "https://playintegrity.googleapis.com"
	}
	body, _ := json.Marshal(map[string]string{"integrity_token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/"+url.PathEscape(packageName)+":decodeIntegrityToken", bytes.NewReader(body))
	if err != nil {
		return Verdict{}, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		return Verdict{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest {
		return Verdict{Detail: "Google could not read the statement (forged or broken)"}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return Verdict{}, fmt.Errorf("play integrity returned %d", resp.StatusCode)
	}
	var p payload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&p); err != nil {
		return Verdict{}, err
	}
	return judge(p, packageName, nonce, time.Now()), nil
}

// judge applies our rules to a decoded statement.
func judge(p payload, packageName, nonce string, now time.Time) Verdict {
	t := p.TokenPayloadExternal
	if t.RequestDetails.RequestPackageName != packageName || t.AppIntegrity.PackageName != packageName {
		return Verdict{Detail: "statement is for another app"}
	}
	if t.RequestDetails.Nonce != nonce {
		return Verdict{Detail: "statement was not made for this check (old or copied)"}
	}
	var ms int64
	if _, err := fmt.Sscan(t.RequestDetails.TimestampMillis, &ms); err != nil || now.Sub(time.UnixMilli(ms)).Abs() > maxAge {
		return Verdict{Detail: "statement is too old"}
	}
	if t.AppIntegrity.AppRecognitionVerdict != "PLAY_RECOGNIZED" {
		return Verdict{Detail: "the app is not the real app from Google Play (" + strings.ToLower(t.AppIntegrity.AppRecognitionVerdict) + ")"}
	}
	dev := t.DeviceIntegrity.DeviceRecognitionVerdict
	basic := slices.Contains(dev, "MEETS_BASIC_INTEGRITY") || slices.Contains(dev, "MEETS_DEVICE_INTEGRITY") || slices.Contains(dev, "MEETS_STRONG_INTEGRITY")
	if !slices.Contains(dev, "MEETS_DEVICE_INTEGRITY") && !slices.Contains(dev, "MEETS_STRONG_INTEGRITY") {
		if basic {
			return Verdict{Basic: true, Detail: "real app; the phone passes only the basic check (custom software)"}
		}
		return Verdict{Detail: "the phone fails Android's integrity check (rooted, emulator or modified)"}
	}
	return Verdict{OK: true, Basic: true, Detail: "passed"}
}

// ErrNotSetUp means the owner has not added the Google service account yet.
var ErrNotSetUp = errors.New("play integrity is not set up")

// Check signs in to Google with the service account (the console Connections switchboard's Test button).
func (g *Google) Check(ctx context.Context) error {
	_, err := g.token(ctx)
	return err
}
