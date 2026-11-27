package settings

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/db"
	"hyperlocall/internal/secretbox"
)

// Where a setting's current value came from (shown in the admin console).
const (
	SourceAdmin       = "admin"       // saved in the admin console
	SourceEnvironment = "environment" // starting value from the server's environment
	SourceDefault     = "default"     // built-in default
)

// entry is one saved row.
type entry struct {
	value  string    // plain value ('' for secrets)
	sealed string    // sealed secret ('' for plain values)
	hint   string    // safe preview of a secret
	by     string    // who saved it
	at     time.Time // when it was saved
}

// Store reads and writes platform settings. Values are cached for a few seconds, so every
// part of the server sees a change within moments, without a restart, and without asking the
// database on every request.
type Store struct {
	Pool       *pgxpool.Pool
	Box        *secretbox.Box    // nil when SETTINGS_ENCRYPTION_KEY is missing: secrets cannot be saved
	Production bool              // live-server rules (no printed OTPs, no fake providers)
	Seeds      map[string]string // starting values taken from the environment at install time
	MaxAge     time.Duration     // how long cached values are trusted (default 5 seconds)

	mu       sync.Mutex       // protects the fields below
	rows     map[string]entry // cached saved rows
	loadedAt time.Time        // when rows was read
	warned   bool             // a load failure was already logged
}

// snapshot returns the cached rows, reloading them when they are older than MaxAge.
// If the database cannot be reached, the last good copy keeps being used.
func (s *Store) snapshot() map[string]entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	maxAge := s.MaxAge
	if maxAge == 0 {
		maxAge = 5 * time.Second
	}
	if s.rows != nil && time.Since(s.loadedAt) < maxAge {
		return s.rows
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rows, err := s.load(ctx)
	if err != nil {
		if !s.warned {
			slog.Warn("settings: could not load from the database; using the last known values", "err", err)
			s.warned = true
		}
		if s.rows == nil {
			s.rows = map[string]entry{}
		}
		return s.rows
	}
	s.rows, s.loadedAt, s.warned = rows, time.Now(), false
	return s.rows
}

// load reads every saved row.
func (s *Store) load(ctx context.Context) (map[string]entry, error) {
	out := map[string]entry{}
	if s.Pool == nil {
		return out, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT key, value, sealed, hint, updated_by, updated_at FROM platform_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var e entry
		if err := rows.Scan(&k, &e.value, &e.sealed, &e.hint, &e.by, &e.at); err != nil {
			return nil, err
		}
		out[k] = e
	}
	return out, rows.Err()
}

// Invalidate makes the next read reload from the database (used right after a save).
func (s *Store) Invalidate() {
	s.mu.Lock()
	s.loadedAt = time.Time{}
	s.mu.Unlock()
}

// lookup returns a setting's value and where it came from.
func (s *Store) lookup(key string) (string, string) {
	d, ok := Lookup(key)
	if !ok {
		return "", SourceDefault
	}
	if e, ok := s.snapshot()[key]; ok {
		if d.IsSecret() {
			if e.sealed == "" {
				return "", SourceAdmin // the owner removed it on purpose
			}
			if s.Box == nil {
				return "", SourceAdmin
			}
			plain, err := s.Box.Open(e.sealed)
			if err != nil {
				slog.Error("settings: a saved secret cannot be decrypted (was SETTINGS_ENCRYPTION_KEY changed?)", "key", key)
				return "", SourceAdmin
			}
			return plain, SourceAdmin
		}
		return e.value, SourceAdmin
	}
	if v, ok := s.Seeds[key]; ok && v != "" {
		return v, SourceEnvironment
	}
	return d.Default, SourceDefault
}

// Text returns a setting as text (secrets included, decrypted).
func (s *Store) Text(key string) string { v, _ := s.lookup(key); return v }

// Secret returns a secret's plain value (only for use inside the server, never sent out).
func (s *Store) Secret(key string) string { return s.Text(key) }

// Int returns a number setting, falling back to its default if the stored text is broken.
func (s *Store) Int(key string) int64 {
	if n, err := strconv.ParseInt(strings.TrimSpace(s.Text(key)), 10, 64); err == nil {
		return n
	}
	d, _ := Lookup(key)
	n, _ := strconv.ParseInt(d.Default, 10, 64)
	return n
}

// Bool returns an on/off setting.
func (s *Store) Bool(key string) bool { return s.Text(key) == "true" }

// List returns a list setting.
func (s *Store) List(key string) []string { return SplitList(s.Text(key)) }

// Duration returns a number setting as a time span, given the unit it is stored in.
func (s *Store) Duration(key string, unit time.Duration) time.Duration {
	return time.Duration(s.Int(key)) * unit
}

// IsProduction reports whether live-server rules apply.
func (s *Store) IsProduction() bool { return s.Production }

// Change is one setting the owner wants to change.
type Change struct {
	Key   string
	Value string // ignored when Clear is set; for secrets an empty Value means "keep the saved one"
	Clear bool   // go back to the environment value / default (secrets: remove the saved key)
}

// ErrUnknownSetting is returned for a key that is not in the registry.
var ErrUnknownSetting = errors.New("unknown setting")

// Save checks and writes changes inside the caller's transaction. It refuses the whole save
// if any value, or the combination of values, is not allowed. It returns what changed, for the
// audit log (secrets appear only as "set" or "not set").
func (s *Store) Save(ctx context.Context, q db.Querier, changes []Change, by string) ([]Changed, error) {
	pending := map[string]Change{}
	for _, c := range changes {
		d, ok := Lookup(c.Key)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownSetting, c.Key)
		}
		c.Value = strings.TrimSpace(c.Value)
		if d.IsSecret() && !c.Clear && c.Value == "" {
			continue // blank secret field = keep what is saved
		}
		if !c.Clear {
			if err := d.check(c.Value, s.Production); err != nil {
				return nil, err
			}
			if d.IsSecret() && s.Box == nil {
				return nil, errors.New("set SETTINGS_ENCRYPTION_KEY on the server before saving keys")
			}
		}
		pending[c.Key] = c
	}
	// Check the settings together, as they would be after this save.
	after := func(key string) string {
		if c, ok := pending[key]; ok {
			if c.Clear {
				d, _ := Lookup(key)
				if d.IsSecret() {
					return ""
				}
				if v, ok := s.Seeds[key]; ok && v != "" {
					return v
				}
				return d.Default
			}
			return c.Value
		}
		return s.Text(key)
	}
	if problems := checkAll(after, s.Production); len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}

	var changed []Changed
	for key, c := range pending {
		d, _ := Lookup(key)
		var err error
		switch {
		case c.Clear && d.IsSecret():
			// Keep a row with no secret, so the environment value is not used again by accident.
			_, err = q.Exec(ctx, `INSERT INTO platform_settings (key, value, sealed, hint, updated_by, updated_at) VALUES ($1,'','','',$2,now())
				ON CONFLICT (key) DO UPDATE SET value = '', sealed = '', hint = '', updated_by = $2, updated_at = now()`, key, by)
		case c.Clear:
			_, err = q.Exec(ctx, `DELETE FROM platform_settings WHERE key = $1`, key)
		case d.IsSecret():
			sealed, serr := s.Box.Seal(c.Value)
			if serr != nil {
				return nil, serr
			}
			_, err = q.Exec(ctx, `INSERT INTO platform_settings (key, value, sealed, hint, updated_by, updated_at) VALUES ($1,'',$2,$3,$4,now())
				ON CONFLICT (key) DO UPDATE SET value = '', sealed = $2, hint = $3, updated_by = $4, updated_at = now()`,
				key, sealed, hintFor(d, c.Value), by)
		default:
			_, err = q.Exec(ctx, `INSERT INTO platform_settings (key, value, updated_by, updated_at) VALUES ($1,$2,$3,now())
				ON CONFLICT (key) DO UPDATE SET value = $2, sealed = '', hint = '', updated_by = $3, updated_at = now()`, key, c.Value, by)
		}
		if err != nil {
			return nil, err
		}
		changed = append(changed, Changed{Key: key, Before: s.auditValue(d, s.Text(key)), After: s.auditValue(d, after(key))})
	}
	return changed, nil
}

// hintFor makes a safe preview of a secret.
func hintFor(d Def, value string) string {
	if d.Kind == KindSecretJSON {
		return "JSON file saved"
	}
	return secretbox.Hint(value)
}

// View is one setting as shown in the admin console. Secrets carry only Saved and Hint.
type View struct {
	Def
	Value     string    `json:"value,omitempty"`
	Saved     bool      `json:"saved,omitempty"`
	Hint      string    `json:"hint,omitempty"`
	Source    string    `json:"source"`
	UpdatedBy string    `json:"updated_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// Views returns every setting for the admin console, without revealing secrets.
func (s *Store) Views() []View {
	rows := s.snapshot()
	defs := Defs()
	out := make([]View, 0, len(defs))
	for _, d := range defs {
		v := View{Def: d}
		value, source := s.lookup(d.Key)
		v.Source = source
		if e, ok := rows[d.Key]; ok {
			v.UpdatedBy, v.UpdatedAt = e.by, e.at
		}
		if d.IsSecret() {
			v.Saved = value != ""
			if e, ok := rows[d.Key]; ok {
				v.Hint = e.hint
			} else if value != "" {
				v.Hint = hintFor(d, value) + " (from environment)"
			}
		} else {
			v.Value = value
		}
		out = append(out, v)
	}
	return out
}

// checkAll runs every multi-setting rule and collects the problems.
func checkAll(get Getter, production bool) []string {
	var problems []string
	for _, c := range checks() {
		problems = append(problems, c(get, production)...)
	}
	return problems
}

// ProductionProblems lists every reason the current settings are unsafe on a live server: a
// test-only value in use (for example a fake provider) or a broken multi-setting rule. The server
// refuses to start in production while this list is not empty.
func (s *Store) ProductionProblems() []string {
	var problems []string
	for _, d := range Defs() {
		if len(d.NotInProduction) == 0 {
			continue
		}
		value := s.Text(d.Key)
		values := []string{value}
		if d.Kind == KindList {
			values = SplitList(value)
		}
		for _, v := range values {
			if slices.Contains(d.NotInProduction, v) {
				problems = append(problems, fmt.Sprintf("%s (%s) is %q, which is for testing only", d.Label, d.Key, v))
			}
		}
	}
	return append(problems, checkAll(s.Text, true)...)
}

// Changed is one saved setting as written to the audit log.
type Changed struct {
	Key    string `json:"key"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// auditValue is what the audit log may show of a value: the value itself, or for a secret only
// whether one is set.
func (s *Store) auditValue(d Def, v string) string {
	if d.IsSecret() {
		if v == "" {
			return "not set"
		}
		return "set"
	}
	return v
}
