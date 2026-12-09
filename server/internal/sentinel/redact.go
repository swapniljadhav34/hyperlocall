// Package sentinel is the AI operations harness. It sleeps most of the time, checks the
// system at a gentle interval, and wakes an AI "engineer" only when something breaks.
// The AI investigates, prepares a fix on a private copy of the code, proves the fix with
// the project's own checks, and then either applies it (when allowed) or asks the owner
// to approve it. If the AI provider's limit runs out, the harness saves its place, waits
// until the limit resets, and continues from exactly where it stopped.
package sentinel

import (
	"os"
	"regexp"
	"sort"
	"strings"
)

// secretPatterns match common secret formats, so they are hidden even when we do not know
// the exact value (for example a key pasted into a log line).
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{10,}`),                                    // Anthropic keys
	regexp.MustCompile(`sk-[A-Za-z0-9_\-]{20,}`),                                        // OpenAI-style keys
	regexp.MustCompile(`xai-[A-Za-z0-9_\-]{20,}`),                                       // xAI keys
	regexp.MustCompile(`AIza[0-9A-Za-z_\-]{30,}`),                                       // Google API keys
	regexp.MustCompile(`rzp_(live|test)_[A-Za-z0-9]{8,}`),                               // Razorpay key ids
	regexp.MustCompile(`EAA[A-Za-z0-9]{30,}`),                                           // Meta (WhatsApp) access tokens
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{16,}`),                             // bearer tokens
	regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`), // JWTs
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`(?i)(postgres|postgresql|redis|mysql)://[^\s:@/]+:[^\s@/]+@`), // passwords in URLs
}

// secretEnvWords mark environment variables whose values are secrets.
var secretEnvWords = []string{"KEY", "SECRET", "TOKEN", "PASSWORD", "PASS", "PRIVATE", "DATABASE_URL", "REDIS_URL", "CREDENTIAL"}

// Redactor hides secrets in text before it is shown to an AI model or saved in the run log.
type Redactor struct {
	values []string // exact secret values, longest first
}

// NewRedactor collects secret values from the environment plus any extra values given
// (such as the AI provider key loaded from the database).
func NewRedactor(extra ...string) *Redactor {
	seen := map[string]bool{}
	var values []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if len(v) >= 6 && !seen[v] {
			seen[v] = true
			values = append(values, v)
		}
	}
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(name)
		for _, w := range secretEnvWords {
			if strings.Contains(upper, w) {
				add(value)
				break
			}
		}
	}
	for _, v := range extra {
		add(v)
	}
	// Replace longer values first so a short secret inside a long one cannot leave parts behind.
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return &Redactor{values: values}
}

// Clean returns text with every known secret replaced by [REDACTED] and personal data hidden
// (HyperLocall addition: see scrub.go).
func (r *Redactor) Clean(text string) string {
	for _, v := range r.values {
		text = strings.ReplaceAll(text, v, "[REDACTED]")
	}
	for _, p := range secretPatterns {
		text = p.ReplaceAllString(text, "[REDACTED]")
	}
	return ScrubPersonal(text)
}
