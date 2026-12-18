package perms

import (
	"bytes"
	"testing"
)

func TestValidConsent(t *testing.T) {
	for _, a := range ConsentActions {
		if !ValidConsent(a, "") || !ValidConsent(a, "6f1c1a2e-1111-4222-8333-944455556666") || !ValidConsent(a, "42") {
			t.Errorf("%s refused", a)
		}
	}
	for _, c := range [][2]string{{"payout", ""}, {ConsentPromotion, "1; DROP TABLE"}, {"", "1"}} {
		if ValidConsent(c[0], c[1]) {
			t.Errorf("%q %q allowed", c[0], c[1])
		}
	}
	for _, want := range []string{ConsentAdsCampaign, ConsentPromotion, ConsentPromotionOptIn, ConsentCampaignJoin} {
		found := false
		for _, a := range ConsentActions {
			found = found || a == want
		}
		if !found {
			t.Errorf("%s not a consent action", want)
		}
	}
}

func TestHashConsentToken(t *testing.T) {
	a, b := HashConsentToken("abc"), HashConsentToken("abc")
	if len(a) != 32 || !bytes.Equal(a, b) || bytes.Equal(a, HashConsentToken("abd")) {
		t.Error("hash is not a stable sha256")
	}
	if !consentTokenRe.MatchString("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef") || consentTokenRe.MatchString("xyz") {
		t.Error("token pattern")
	}
}
