package upi

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// FuzzVerify feeds random bodies and headers to the bank-callback parser: it must never panic, and
// must never accept a body that was not signed with the secret.
func FuzzVerify(f *testing.F) {
	f.Add([]byte(`{"reference":"HLOABC123","status":"SUCCESS","amount_paise":100,"utr":"123456789012"}`), "deadbeef", int64(0))
	f.Add([]byte(`{}`), "", int64(-1))
	f.Add([]byte(`not json`), "00", int64(1e12))
	const secret = "fuzz-secret-0123456789"
	f.Fuzz(func(t *testing.T, body []byte, sig string, skew int64) {
		r := httptest.NewRequest("POST", "/v1/webhooks/bank", strings.NewReader(string(body)))
		ts := time.Now().Unix() + skew%600
		r.Header.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
		r.Header.Set(HeaderSignature, sig)
		if _, err := Verify(r, body, secret); err == nil && sig != Sign(secret, ts, body) {
			t.Fatalf("accepted an unsigned body %q", body)
		}
		// A correctly signed body may parse or not, but must not panic.
		r.Header.Set(HeaderSignature, Sign(secret, ts, body))
		_, _ = Verify(r, body, secret)
	})
}
