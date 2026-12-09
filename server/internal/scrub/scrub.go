// Package scrub hides personal data in free text (MASTER_PROMPT 5.13 addition 2, and 1.5: nothing
// personal goes to an outside service or a log). Sentinel runs it on everything that can reach an AI
// provider or its run log; the crash endpoint runs it on app crash messages before saving them. It
// hides phones, emails, UPI IDs, OTPs and order codes, tokens, PAN and Aadhaar-like numbers, and the
// values of personal fields (names, addresses, landmarks) in JSON and key=value logs.
package scrub

import (
	"regexp"
	"strings"
)

// personalFields are field names whose values are personal data, wherever they appear.
const personalFields = `name|full_name|customer_name|first_name|last_name|display_name|contact_name|` +
	`address|address_line|address_line1|address_line2|line1|line2|landmark|house|street|flat|` +
	`phone|mobile|phone_number|email|upi|upi_id|vpa|payer_vpa|payee_vpa|otp|handover_code|delivery_code|pickup_code|` +
	`gstin|pan|aadhaar|dob|lat|lng|latitude|longitude`

// scrubRule is one pattern and what replaces it. Replacements may put back captured groups ($1, $2)
// so the separator before or after a number is not swallowed.
type scrubRule struct {
	re   *regexp.Regexp
	with string
}

// scrubRules are applied in order. Emails come before UPI IDs (an email has a dot after the @).
var scrubRules = []scrubRule{
	// "name": "Asha", "address": {...} is handled for plain strings; nested objects keep their keys.
	{regexp.MustCompile(`(?i)("(?:` + personalFields + `)"\s*:\s*)"(?:[^"\\]|\\.)*"`), `$1"[HIDDEN]"`},
	// key=value log lines: phone=+919876543210 name="Asha Rao"
	{regexp.MustCompile(`(?i)(\b(?:` + personalFields + `)=)("(?:[^"\\]|\\.)*"|[^\s,;&]+)`), `$1[HIDDEN]`},
	{regexp.MustCompile(`(?i)[a-z0-9._%+\-]{1,64}@[a-z0-9\-]{1,63}(?:\.[a-z0-9\-]{1,63})+`), `[EMAIL]`},
	{regexp.MustCompile(`(?i)\b[a-z0-9._\-]{2,256}@[a-z]{2,64}\b`), `[UPI-ID]`},
	{regexp.MustCompile(`(?i)\b(otp|one[\s-]?time[\s-]?(?:password|code)|verification code|delivery code|handover code|order code|pin)(\W{0,6})[0-9]{4,8}\b`), `$1$2[CODE]`},
	{regexp.MustCompile(`(?i)\b((?:access|refresh|session|auth|id)?_?token)(["'\s:=]{1,4})[A-Za-z0-9._\-]{16,}`), `$1$2[TOKEN]`},
	{regexp.MustCompile(`\b[A-Z]{5}[0-9]{4}[A-Z]\b`), `[PAN]`},
	{regexp.MustCompile(`(^|[^0-9])[2-9][0-9]{3}[\s-]?[0-9]{4}[\s-]?[0-9]{4}($|[^0-9])`), `$1[ID-NUMBER]$2`},
	{regexp.MustCompile(`(^|[^0-9+])(?:\+?91[\s-]?|0)?[6-9][0-9]{4}[\s-]?[0-9]{5}($|[^0-9])`), `$1[PHONE]$2`},
}

// Personal hides personal data in text.
func Personal(text string) string {
	for _, r := range scrubRules {
		// Twice: neighbouring matches share the separator between them, so one pass can miss the second.
		text = r.re.ReplaceAllString(text, r.with)
		if strings.Contains(r.with, "$") {
			text = r.re.ReplaceAllString(text, r.with)
		}
	}
	return text
}
