package settings

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// EnvPrefix starts an environment variable that seeds one console setting:
//
//	HL_SET_TELEGRAM__BOT_TOKEN=123456:AA...        → telegram.bot_token
//	HL_SET_ROUTING__OSRM_URL=http://osrm:5000      → routing.osrm_url
//	HL_SET_PUSH__FCM_SERVICE_ACCOUNT_JSON_FILE=/run/secrets/fcm.json   (the file's contents)
//
// The key is upper-cased with each dot written as two underscores. A name ending in _FILE reads the
// value from that file (for long or multi-line secrets such as a JSON key). A seed is only a
// starting value: a value saved in the admin console wins. Without seeds a fresh live server could
// never start, because the production checks need keys that are otherwise saved in the console.
const EnvPrefix = "HL_SET_"

// EnvSeeds reads every HL_SET_ variable from environ (os.Environ()). It refuses unknown keys and
// values that break a setting's own rules, so a typo stops the server instead of being ignored.
// production applies the live-server rules (for example no "fake" choices).
func EnvSeeds(environ []string, production bool) (map[string]string, error) {
	out := map[string]string{}
	var problems []string
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(name, EnvPrefix) {
			continue
		}
		raw := strings.TrimPrefix(name, EnvPrefix)
		fromFile := false
		key := envKey(raw)
		if _, found := Lookup(key); !found && strings.HasSuffix(raw, "_FILE") {
			key, fromFile = envKey(strings.TrimSuffix(raw, "_FILE")), true
		}
		d, found := Lookup(key)
		if !found {
			problems = append(problems, name+": no setting is called "+key)
			continue
		}
		if fromFile {
			b, err := os.ReadFile(value)
			if err != nil {
				problems = append(problems, name+": the file cannot be read")
				continue
			}
			value = strings.TrimRight(string(b), "\r\n")
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if !d.IsSecret() {
			if err := d.check(value, production); err != nil {
				problems = append(problems, name+": "+err.Error())
				continue
			}
		}
		out[key] = value
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("settings from the environment:\n - %s", strings.Join(problems, "\n - "))
	}
	return out, nil
}

// envKey turns TELEGRAM__BOT_TOKEN into telegram.bot_token.
func envKey(raw string) string {
	return strings.ReplaceAll(strings.ToLower(raw), "__", ".")
}

// EnvName turns a setting key into its HL_SET_ variable name (for docs and error messages).
func EnvName(key string) string {
	return EnvPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "__"))
}
