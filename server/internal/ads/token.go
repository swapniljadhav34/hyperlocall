package ads

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Token is what an ad's view and click events carry back: which campaign and creative were shown,
// where, and the price a click costs. It is signed, so an app cannot change the price or invent ads.
type Token struct {
	CampaignID string
	CreativeID string
	Slot       string
	PricePaise int64
	Expires    time.Time
}

// ErrBadToken means a token was changed, made up or is too old.
var ErrBadToken = errors.New("bad ad token")

// tokenLife is how long a shown ad can still be counted.
const tokenLife = 24 * time.Hour

// Sign makes the token string.
func (t Token) Sign(key []byte) string {
	body := strings.Join([]string{t.CampaignID, t.CreativeID, t.Slot, strconv.FormatInt(t.PricePaise, 10), strconv.FormatInt(t.Expires.Unix(), 10)}, "|")
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString([]byte(body)) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:20])
}

// ParseToken checks a token's signature and age.
func ParseToken(s string, key []byte, now time.Time) (Token, error) {
	body64, sig64, ok := strings.Cut(s, ".")
	if !ok || len(s) > 400 {
		return Token{}, ErrBadToken
	}
	body, err1 := base64.RawURLEncoding.DecodeString(body64)
	sig, err2 := base64.RawURLEncoding.DecodeString(sig64)
	if err1 != nil || err2 != nil {
		return Token{}, ErrBadToken
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	if !hmac.Equal(sig, mac.Sum(nil)[:20]) {
		return Token{}, ErrBadToken
	}
	parts := strings.Split(string(body), "|")
	if len(parts) != 5 {
		return Token{}, ErrBadToken
	}
	price, err1 := strconv.ParseInt(parts[3], 10, 64)
	exp, err2 := strconv.ParseInt(parts[4], 10, 64)
	if err1 != nil || err2 != nil || price < 0 {
		return Token{}, ErrBadToken
	}
	t := Token{CampaignID: parts[0], CreativeID: parts[1], Slot: parts[2], PricePaise: price, Expires: time.Unix(exp, 0)}
	if !now.Before(t.Expires) {
		return Token{}, ErrBadToken
	}
	return t, nil
}
