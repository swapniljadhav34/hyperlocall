// Package upi builds UPI payment links and checks signed payment callbacks from banks.
//
// Money routes (MASTER_PROMPT 5.16.1):
//   - Goods are paid straight to the STORE's UPI ID.
//   - Parcels, platform services and store credit top-ups are paid to the PLATFORM's UPI ID.
//   - Cards and EMI go through Razorpay (package payments), never through this package.
//
// A payment counts only after a trusted confirmation: a signed callback from the receiving bank,
// the store confirming its own UPI receipt, or finance entering the bank UTR. The "success" screen
// of the payer's UPI app is never trusted.
package upi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Merchant category codes printed in UPI links (they tell the payer's app what is being paid for).
const (
	MCCGrocery  = "5411" // grocery stores and supermarkets (goods)
	MCCCourier  = "4215" // courier services
	MCCServices = "7399" // business services (platform credits)
)

// vpaPattern is a careful check for a UPI ID (name@handle).
var vpaPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.\-_]{1,255}@[a-zA-Z][a-zA-Z0-9]{1,63}$`)

// ValidVPA reports whether s looks like a UPI ID.
func ValidVPA(s string) bool { return vpaPattern.MatchString(s) }

// utrPattern is the 12-digit UPI transaction reference (RRN) shown in every UPI app.
var utrPattern = regexp.MustCompile(`^[0-9]{12}$`)

// ValidUTR reports whether s looks like a UPI transaction number.
func ValidUTR(s string) bool { return utrPattern.MatchString(s) }

// NormalizeUTR returns a typed UTR in its stored form: spaces, dashes and other separators that bank
// apps show or that people type are removed, so "1234 5678-9012" and "123456789012" are the same
// number (and the replay guard sees them as one). Check the result with ValidUTR.
func NormalizeUTR(s string) string {
	b := make([]byte, 0, 12)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			b = append(b, c)
		case c == ' ' || c == '-' || c == '.' || c == '\t' || c == '\n' || c == '\r':
		default:
			return s // not a UTR at all: let ValidUTR refuse it as typed
		}
	}
	return string(b)
}

// refAlphabet is used for transaction references (no look-alike characters).
const refAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewReference returns an unguessable reference such as "HLO7KQ2M9ZP4X8TB3WV5". UPI allows up to
// 35 letters and digits; ours is the prefix plus 17 random characters.
func NewReference(prefix string) string {
	b := make([]byte, 17)
	_, _ = rand.Read(b)
	out := make([]byte, len(b))
	for i, v := range b {
		out[i] = refAlphabet[int(v)%len(refAlphabet)]
	}
	return prefix + string(out)
}

// LinkParams describes one UPI payment request.
type LinkParams struct {
	PayeeVPA    string
	PayeeName   string
	Reference   string // our transaction reference ("tr"), echoed back by the bank
	Note        string // shown in the payer's app ("tn")
	AmountPaise int64
	MCC         string
}

// Link builds a standard upi://pay link that opens GPay, PhonePe, Paytm, BHIM and every other UPI
// app, and can be shown as a QR code. The amount is fixed so the payer cannot change it.
func Link(p LinkParams) (string, error) {
	if !ValidVPA(p.PayeeVPA) {
		return "", errors.New("the UPI ID to pay is not set up correctly")
	}
	if p.AmountPaise <= 0 || p.AmountPaise > 10_000_000_00 {
		return "", errors.New("invalid amount")
	}
	if p.Reference == "" || len(p.Reference) > 35 {
		return "", errors.New("invalid reference")
	}
	q := url.Values{}
	q.Set("pa", p.PayeeVPA)
	q.Set("pn", trimRunes(p.PayeeName, 40))
	q.Set("tr", p.Reference)
	q.Set("tn", trimRunes(p.Note, 50))
	q.Set("am", Rupees(p.AmountPaise))
	q.Set("cu", "INR")
	if p.MCC != "" {
		q.Set("mc", p.MCC)
	}
	// UPI apps expect %20 rather than + for spaces.
	return "upi://pay?" + strings.ReplaceAll(q.Encode(), "+", "%20"), nil
}

// Rupees formats paise as the "123.45" text UPI requires.
func Rupees(paise int64) string { return fmt.Sprintf("%d.%02d", paise/100, paise%100) }

// trimRunes shortens text to n characters without breaking a letter in half.
func trimRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---------------------------------------------------------------- signed bank callbacks

// Callback is the payment notice a bank (or a tiny adapter in front of it) sends us.
type Callback struct {
	Reference   string `json:"reference"`    // our "tr"
	Status      string `json:"status"`       // SUCCESS, FAILED or PENDING
	AmountPaise int64  `json:"amount_paise"` // amount actually received
	UTR         string `json:"utr"`
	PayerVPA    string `json:"payer_vpa"`
}

// Paid reports whether the callback says the money arrived.
func (c Callback) Paid() bool { return strings.EqualFold(c.Status, "SUCCESS") }

// Failed reports whether the callback says the payment failed.
func (c Callback) Failed() bool { return strings.EqualFold(c.Status, "FAILED") }

// callbackMaxAge refuses old (replayed) callbacks.
const callbackMaxAge = 5 * time.Minute

// Header names carrying the signature.
const (
	HeaderTimestamp = "X-HL-Timestamp"
	HeaderSignature = "X-HL-Signature"
)

// Sign computes the signature a bank adapter must send: hex(HMAC-SHA256(secret, timestamp + "." + body)).
func Sign(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10) + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// ErrBadCallback is returned for any callback that must not be trusted.
var ErrBadCallback = errors.New("callback refused")

// VerifySignature checks that a callback body was signed with secret within the last five
// minutes. A missing secret, a bad or missing signature, or an old timestamp all fail.
func VerifySignature(r *http.Request, body []byte, secret string) error {
	if len(secret) < 16 {
		return fmt.Errorf("%w: callbacks are not configured", ErrBadCallback)
	}
	ts, err := strconv.ParseInt(r.Header.Get(HeaderTimestamp), 10, 64)
	if err != nil {
		return fmt.Errorf("%w: missing timestamp", ErrBadCallback)
	}
	if age := time.Since(time.Unix(ts, 0)); math.Abs(age.Seconds()) > callbackMaxAge.Seconds() {
		return fmt.Errorf("%w: too old", ErrBadCallback)
	}
	want := Sign(secret, ts, body)
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(r.Header.Get(HeaderSignature)))) {
		return fmt.Errorf("%w: bad signature", ErrBadCallback)
	}
	return nil
}

// FakeUTR makes a random 12-digit transaction number. Only fakes (development and tests) use it.
func FakeUTR() string {
	b := make([]byte, 11)
	_, _ = rand.Read(b)
	out := []byte{'9'}
	for _, v := range b {
		out = append(out, '0'+v%10)
	}
	return string(out)
}

// Verify checks a callback's signature and freshness, then decodes it.
func Verify(r *http.Request, body []byte, secret string) (Callback, error) {
	if err := VerifySignature(r, body, secret); err != nil {
		return Callback{}, err
	}
	var c Callback
	if err := json.Unmarshal(body, &c); err != nil {
		return Callback{}, fmt.Errorf("%w: %v", ErrBadCallback, err)
	}
	if c.Reference == "" || len(c.Reference) > 35 {
		return Callback{}, fmt.Errorf("%w: missing reference", ErrBadCallback)
	}
	if c.Paid() && !ValidUTR(c.UTR) {
		return Callback{}, fmt.Errorf("%w: missing UTR", ErrBadCallback)
	}
	return c, nil
}
