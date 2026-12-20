package notify

// Push senders, ported from the current HyperLocall project (reviewed line by line): Firebase
// Cloud Messaging HTTP v1 with a service account, and Apple push with a .p8 key. Both are optional
// channels the owner switches on in the console; keys stay sealed in the settings.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Message is one push message.
type Message struct {
	Title    string            `json:"title"`
	Body     string            `json:"body"`
	Data     map[string]string `json:"data,omitempty"`
	Urgent   bool              `json:"urgent,omitempty"`
	Collapse string            `json:"collapse,omitempty"`
}

// ErrInvalidToken means the app was removed or the token expired; the token is deleted.
var ErrInvalidToken = errors.New("push token is no longer valid")

// FCM sends through the FCM HTTP v1 API using a Google service account.
type FCM struct {
	projectID, clientEmail, tokenURI string
	key                              *rsa.PrivateKey
	client                           *http.Client

	mu          sync.Mutex
	accessToken string
	expires     time.Time
}

// NewFCM builds the sender from the service-account JSON pasted into the console.
func NewFCM(raw []byte) (*FCM, error) {
	var sa struct {
		ProjectID   string `json:"project_id"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal(raw, &sa); err != nil {
		return nil, err
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("read the Firebase private key: %w", err)
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	if !strings.HasPrefix(sa.TokenURI, "https://") {
		return nil, errors.New("the Firebase token address must use https")
	}
	return &FCM{projectID: sa.ProjectID, clientEmail: sa.ClientEmail, key: key, tokenURI: sa.TokenURI, client: &http.Client{Timeout: 10 * time.Second}}, nil
}

// token returns a cached OAuth access token, fetching a new one when it is about to expire.
func (f *FCM) token(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.accessToken != "" && time.Until(f.expires) > time.Minute {
		return f.accessToken, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": f.clientEmail, "aud": f.tokenURI, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		"scope": "https://www.googleapis.com/auth/firebase.messaging",
	}).SignedString(f.key)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := f.client.Do(req)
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
	f.accessToken, f.expires = tok.AccessToken, now.Add(time.Duration(tok.ExpiresIn)*time.Second)
	return f.accessToken, nil
}

// Send delivers m to one Android device.
func (f *FCM) Send(ctx context.Context, deviceToken string, m Message) error {
	access, err := f.token(ctx)
	if err != nil {
		return err
	}
	priority, apnsPriority := "normal", "5"
	if m.Urgent {
		priority, apnsPriority = "high", "10"
	}
	body := map[string]any{"message": map[string]any{
		"token":        deviceToken,
		"notification": map[string]string{"title": m.Title, "body": m.Body},
		"data":         m.Data,
		"android":      map[string]any{"priority": priority, "collapse_key": m.Collapse},
		"apns":         map[string]any{"headers": map[string]string{"apns-priority": apnsPriority}},
	}}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://fcm.googleapis.com/v1/projects/"+url.PathEscape(f.projectID)+"/messages:send", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return ErrInvalidToken
	default:
		return fmt.Errorf("fcm returned %d", resp.StatusCode)
	}
}

// APNs sends straight to Apple's push service with the team's .p8 key (token-based auth).
type APNs struct {
	keyID, teamID string
	key           *ecdsa.PrivateKey
	client        *http.Client
	// BaseURL can point at a test server.
	BaseURL string

	mu     sync.Mutex
	jwt    string
	issued time.Time
}

// NewAPNs builds a sender from the .p8 key text and its ids.
func NewAPNs(p8, keyID, teamID string) (*APNs, error) {
	key, err := jwt.ParseECPrivateKeyFromPEM([]byte(p8))
	if err != nil {
		return nil, fmt.Errorf("read the Apple push key: %w", err)
	}
	return &APNs{keyID: keyID, teamID: teamID, key: key, client: &http.Client{Timeout: 10 * time.Second}}, nil
}

// bearer returns a signed provider token, re-used for 40 minutes (Apple refuses tokens older than
// an hour and tokens refreshed too often).
func (a *APNs) bearer() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jwt != "" && time.Since(a.issued) < 40*time.Minute {
		return a.jwt, nil
	}
	t := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": a.teamID, "iat": time.Now().Unix()})
	t.Header["kid"] = a.keyID
	s, err := t.SignedString(a.key)
	if err != nil {
		return "", err
	}
	a.jwt, a.issued = s, time.Now()
	return s, nil
}

// apnsToken is the shape of an Apple device token.
var apnsToken = regexp.MustCompile(`^[0-9a-fA-F]{64,200}$`)

// Send delivers m to one iPhone of the app with bundle id topic.
func (a *APNs) Send(ctx context.Context, deviceToken, topic string, m Message) error {
	if !apnsToken.MatchString(deviceToken) {
		return ErrInvalidToken
	}
	bearer, err := a.bearer()
	if err != nil {
		return err
	}
	aps := map[string]any{"alert": map[string]string{"title": m.Title, "body": m.Body}, "sound": "default"}
	if m.Urgent {
		aps["interruption-level"] = "time-sensitive"
	}
	payload := map[string]any{"aps": aps}
	for k, v := range m.Data {
		if k != "aps" {
			payload[k] = v
		}
	}
	raw, _ := json.Marshal(payload)
	base := a.BaseURL
	if base == "" {
		base = "https://api.push.apple.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+deviceToken, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "bearer "+bearer)
	req.Header.Set("apns-topic", topic)
	req.Header.Set("apns-push-type", "alert")
	if m.Urgent {
		req.Header.Set("apns-priority", "10")
	} else {
		req.Header.Set("apns-priority", "5")
	}
	if m.Collapse != "" && len(m.Collapse) <= 64 {
		req.Header.Set("apns-collapse-id", m.Collapse)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusGone:
		return ErrInvalidToken
	case http.StatusBadRequest:
		var e struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Reason == "BadDeviceToken" || e.Reason == "DeviceTokenNotForTopic" {
			return ErrInvalidToken
		}
		return fmt.Errorf("apple push refused: %s", e.Reason)
	default:
		return fmt.Errorf("apple push returned %d", resp.StatusCode)
	}
}

// Check signs in to Google with the service account (the console Connections switchboard's Test button).
func (f *FCM) Check(ctx context.Context) error {
	_, err := f.token(ctx)
	return err
}
