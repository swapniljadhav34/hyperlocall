// Package settings holds every business setting the owner can change from the admin console:
// fees, limits, timings, provider choices and provider keys.
//
// Each module registers the definitions of its own settings (label, help text, type, allowed
// range, default) with Register, usually from its package's init function. A setting's value
// comes from, in order: what the owner saved in the admin console, the starting value taken from
// the server's environment at install time, or the built-in default.
//
// Secrets (API keys, webhook secrets) are sealed before saving and never sent back to the
// browser: the console sees only "saved" and a short hint.
//
// Values that need a professional's answer before launch are marked (CA) or (Lawyer) in their
// help text, and are always settings, never constants in code.
package settings

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kind is the type of a setting, which decides how it is shown and checked.
type Kind string

// The kinds of settings.
const (
	KindText       Kind = "text"        // free text
	KindNumber     Kind = "number"      // a whole number within Min..Max
	KindBool       Kind = "bool"        // on/off ("true" or "false")
	KindChoice     Kind = "choice"      // one of Options
	KindList       Kind = "list"        // several of Options, comma-separated
	KindSecret     Kind = "secret"      // a key or password: write-only, stored sealed
	KindSecretJSON Kind = "secret_json" // a JSON credentials file, pasted in: write-only, stored sealed
)

// keyPattern is the shape of every setting key: lower-case words joined by dots, at least two parts.
var keyPattern = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// Def describes one setting.
type Def struct {
	// Key is the unique name, "area.name", for example "delivery.offer_seconds".
	Key string `json:"key"`
	// Group is the heading the console shows the setting under.
	Group string `json:"group"`
	// Label is the short name shown to the owner.
	Label string `json:"label"`
	// Help explains the setting in plain words (and carries any (CA)/(Lawyer) mark).
	Help string `json:"help"`
	// Kind is the type of value.
	Kind Kind `json:"kind"`
	// Default is the built-in value (never sent to the console for secrets).
	Default string `json:"-"`
	// Unit is shown next to numbers: paise, bp, seconds, minutes, metres, days.
	Unit string `json:"unit,omitempty"`
	// Min and Max bound a number.
	Min int64 `json:"min,omitempty"`
	Max int64 `json:"max,omitempty"`
	// Options lists the allowed values of a choice or list.
	Options []string `json:"options,omitempty"`
	// NotInProduction lists values refused on a live server (for example "fake" providers).
	NotInProduction []string `json:"not_in_production,omitempty"`
	// Pattern, when set, is a regular expression a text value must match.
	Pattern string `json:"-"`
	// PatternHelp explains Pattern in plain words.
	PatternHelp string `json:"-"`
	// MaxLength caps a text value (default 500 characters).
	MaxLength int `json:"max_length,omitempty"`
	// OwnerOnly marks settings only the owner may change (all secrets are owner-only).
	OwnerOnly bool `json:"owner_only,omitempty"`

	// pattern is Pattern compiled once at registration.
	pattern *regexp.Regexp
}

// IsSecret reports whether a setting is stored sealed and never shown.
func (d Def) IsSecret() bool { return d.Kind == KindSecret || d.Kind == KindSecretJSON }

// Getter returns the value a setting has (or would have after a save).
type Getter func(key string) string

// Check is a rule that involves several settings at once (for example "the furthest search
// distance must be at least the first one"). It returns problems in plain words.
type Check func(get Getter, production bool) []string

// registry is every registered definition and check.
var registry = struct {
	mu     sync.RWMutex
	defs   []Def
	byKey  map[string]int
	checks []Check
	groups []string
}{byKey: map[string]int{}}

// Register adds setting definitions. It panics on a programming mistake (a duplicate key, a bad
// key, a default outside its own limits), so such a mistake is caught by the first test run.
func Register(defs ...Def) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for _, d := range defs {
		if !keyPattern.MatchString(d.Key) {
			panic("settings: bad key " + strconv.Quote(d.Key))
		}
		if _, dup := registry.byKey[d.Key]; dup {
			panic("settings: duplicate key " + d.Key)
		}
		if d.Group == "" || d.Label == "" {
			panic("settings: " + d.Key + " needs a group and a label")
		}
		if d.Pattern != "" {
			d.pattern = regexp.MustCompile(d.Pattern)
		}
		if d.IsSecret() {
			d.OwnerOnly = true
		}
		if !d.IsSecret() {
			if err := d.check(d.Default, false); err != nil {
				panic("settings: default of " + d.Key + " is invalid: " + err.Error())
			}
		}
		registry.byKey[d.Key] = len(registry.defs)
		registry.defs = append(registry.defs, d)
		if !slices.Contains(registry.groups, d.Group) {
			registry.groups = append(registry.groups, d.Group)
		}
	}
}

// RegisterCheck adds a rule that involves several settings.
func RegisterCheck(c Check) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.checks = append(registry.checks, c)
}

// Defs returns every registered definition, in registration order.
func Defs() []Def {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return slices.Clone(registry.defs)
}

// Groups returns the group names in the order they were first registered.
func Groups() []string {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return slices.Clone(registry.groups)
}

// Lookup finds a definition by key.
func Lookup(key string) (Def, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	i, ok := registry.byKey[key]
	if !ok {
		return Def{}, false
	}
	return registry.defs[i], true
}

// checks returns a copy of the registered multi-setting rules.
func checks() []Check {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return slices.Clone(registry.checks)
}

// check validates one value for one setting. production enables the live-server rules.
func (d Def) check(value string, production bool) error {
	switch d.Kind {
	case KindNumber:
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return fmt.Errorf("%s: enter a whole number", d.Label)
		}
		if n < d.Min || n > d.Max {
			return fmt.Errorf("%s: must be between %d and %d", d.Label, d.Min, d.Max)
		}
	case KindBool:
		if value != "true" && value != "false" {
			return fmt.Errorf("%s: must be on or off", d.Label)
		}
	case KindChoice:
		if !slices.Contains(d.Options, value) {
			return fmt.Errorf("%s: choose one of %s", d.Label, strings.Join(d.Options, ", "))
		}
		if production && slices.Contains(d.NotInProduction, value) {
			return fmt.Errorf("%s: %q is for testing only and is not allowed on a live server", d.Label, value)
		}
	case KindList:
		for _, v := range SplitList(value) {
			if !slices.Contains(d.Options, v) {
				return fmt.Errorf("%s: %q is not one of %s", d.Label, v, strings.Join(d.Options, ", "))
			}
			if production && slices.Contains(d.NotInProduction, v) {
				return fmt.Errorf("%s: %q is for testing only and is not allowed on a live server", d.Label, v)
			}
		}
	case KindText:
		limit := d.MaxLength
		if limit <= 0 {
			limit = 500
		}
		if len([]rune(value)) > limit {
			return fmt.Errorf("%s: too long (at most %d characters)", d.Label, limit)
		}
		if strings.ContainsRune(value, 0) {
			return fmt.Errorf("%s: contains invalid characters", d.Label)
		}
		if d.pattern != nil && !d.pattern.MatchString(value) {
			return fmt.Errorf("%s: should be %s", d.Label, d.PatternHelp)
		}
	case KindSecret:
		if len(value) > 8192 {
			return fmt.Errorf("%s: too long", d.Label)
		}
	case KindSecretJSON:
		if value == "" {
			return nil
		}
		if len(value) > 32_768 || !json.Valid([]byte(value)) {
			return fmt.Errorf("%s: paste the whole JSON file", d.Label)
		}
	default:
		return fmt.Errorf("%s: unknown kind %q", d.Label, d.Kind)
	}
	return nil
}

// SplitList turns "a, b,c" into ["a" "b" "c"], dropping blanks.
func SplitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// InstallerOnly lists values that stay in the server's environment, with the reason in plain words.
var InstallerOnly = []struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}{
	{"DATABASE_URL", "The server needs it to reach the database, where all other settings live."},
	{"SETTINGS_ENCRYPTION_KEY, SENSITIVE_ENCRYPTION_KEY", "They unlock the saved keys and the KYC and health files. Keeping them out of the database means a stolen backup reveals nothing."},
	{"JWT_SECRET, OTP_SECRET", "They protect every login. If they were editable on a web page, one stolen admin session could take over every account."},
	{"PUBLIC_BASE_URL, ALLOWED_ORIGINS, WEB_APP_ORIGINS, MEDIA_BASE_URL", "They must match the domain and HTTPS set-up on the server. A wrong value would lock everyone out of the console."},
	{"HTTP_ADDR, TRUST_PROXY_HEADERS, CACHE_DRIVER, REDIS_URL", "They describe how the server machine itself is wired."},
	{"ADMIN_BOOTSTRAP_EMAIL, ADMIN_BOOTSTRAP_PASSWORD", "Only used once, to create the first owner account."},
}
