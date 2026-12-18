package signals

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/services"
)

// eventIn is one SignalEvent from the app.
type eventIn struct {
	Kind       string `json:"kind"`
	ServeID    string `json:"serve_id"`
	Page       string `json:"page"`
	Ref        string `json:"ref"`
	BlockID    string `json:"block_id"`
	Piece      string `json:"piece"`
	ProductID  string `json:"product_id"`
	StoreID    string `json:"store_id"`
	Position   *int   `json:"position"`
	PricePaise *int64 `json:"price_paise"`
	DiscountBP *int   `json:"discount_bp"`
	Sponsored  bool   `json:"sponsored"`
	Name       string `json:"name"`
	Value      *int   `json:"value"`
}

// batchIn is POST /v1/signals.
type batchIn struct {
	Device string    `json:"device"`
	Build  string    `json:"build"`
	Net    string    `json:"net"`
	Lat    float64   `json:"lat"`
	Lng    float64   `json:"lng"`
	Events []eventIn `json:"events"`
}

var (
	kinds  = []string{"seen", "click", "add", "remove", "wishlist", "search", "perf"}
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// maxBatchesPerHour slows down a device that sends too much.
const maxBatchesPerHour = 240

// ScrubSearch lowercases and trims search words to 60 characters; it returns "" (drop) when they
// hold 5 or more digits or an @, which may be a phone number or an email.
func ScrubSearch(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	if strings.Contains(s, "@") {
		return ""
	}
	digits := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	if digits >= 5 {
		return ""
	}
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:60]))
	}
	return s
}

// cleanName keeps a perf metric name: lower-case letters, digits and underscores, up to 60.
func cleanName(s string) string {
	if len(s) > 60 {
		return ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.') {
			return ""
		}
	}
	return s
}

// row turns one event into a table row; ok is false for an event to drop.
func row(e eventIn, at time.Time, device, user string, zone *int64, net, build string) ([]any, bool) {
	if !slices.Contains(kinds, e.Kind) || len(e.ServeID) > 32 || len(e.Page) > 64 || len(e.Ref) > 64 ||
		len(e.BlockID) > 40 || len(e.Piece) > 16 {
		return nil, false
	}
	name := ""
	switch e.Kind {
	case "search":
		if name = ScrubSearch(e.Name); name == "" {
			return nil, false
		}
	case "perf":
		name = cleanName(e.Name)
	}
	var product, store, position, price, discount, value any
	if uuidRe.MatchString(e.ProductID) {
		product = e.ProductID
	}
	if uuidRe.MatchString(e.StoreID) {
		store = e.StoreID
	}
	if e.Position != nil && *e.Position >= 0 && *e.Position <= 999 {
		position = int16(*e.Position)
	}
	if e.PricePaise != nil && *e.PricePaise >= 0 {
		price = *e.PricePaise
	}
	if e.DiscountBP != nil && *e.DiscountBP >= 0 && *e.DiscountBP <= 10000 {
		discount = int32(*e.DiscountBP)
	}
	if e.Value != nil {
		value = int32(*e.Value)
	}
	var z any
	if zone != nil {
		z = *zone
	}
	return []any{at, e.Kind, device, user, z, e.ServeID, e.Page, e.Ref, e.BlockID, e.Piece, product, store,
		position, price, discount, e.Sponsored, name, value, net, build}, true
}

var columns = []string{"at", "kind", "device_hash", "user_hash", "zone_id", "serve_id", "page", "ref", "block_id", "piece",
	"product_id", "store_id", "position", "price_paise", "discount_bp", "sponsored", "name", "value", "net", "build"}

// ingest answers POST /v1/signals: 1 to 100 events, checked, scrubbed and copied in one batch.
func (s *Service) ingest(w http.ResponseWriter, r *http.Request) {
	var in batchIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Device = strings.TrimSpace(in.Device)
	if in.Device == "" || len(in.Device) > 128 || len(in.Events) == 0 || len(in.Events) > 100 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_signals", "Send a device id and 1 to 100 events."))
		return
	}
	ctx := r.Context()
	device := s.Hash(in.Device)
	if s.Cache != nil {
		if n, err := s.Cache.Incr(ctx, "signals:rate:"+device, time.Hour); err == nil && n > maxBatchesPerHour {
			httpx.WriteError(w, r, &httpx.Error{Status: http.StatusTooManyRequests, Code: "slow_down", Message: "Too many signals."})
			return
		}
	}
	userID := ""
	if s.CallerID != nil {
		userID = s.CallerID(r)
	}
	on, err := s.personalised(ctx, userID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	user := ""
	if !on {
		device = ""
	} else if userID != "" {
		user = s.Hash(userID)
	}
	var zone *int64
	if in.Lat != 0 || in.Lng != 0 {
		if place, err := services.Locate(ctx, s.Pool, in.Lat, in.Lng); err == nil && place.ZoneID > 0 {
			zone = &place.ZoneID // only the zone is kept, never the point
		}
	}
	net := in.Net
	if net != "slow" && net != "offline" {
		net = "ok"
	}
	build := in.Build
	if len(build) > 20 {
		build = build[:20]
	}
	at := time.Now()
	rows := make([][]any, 0, len(in.Events))
	for _, e := range in.Events {
		if rw, ok := row(e, at, device, user, zone, net, build); ok {
			rows = append(rows, rw)
		}
	}
	if len(rows) > 0 {
		if _, err := s.Pool.CopyFrom(ctx, pgx.Identifier{"signal_events"}, columns, pgx.CopyFromRows(rows)); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// personalised reports whether signals may carry hashes: the person's choice, else the default.
func (s *Service) personalised(ctx context.Context, userID string) (bool, error) {
	def := s.Settings.Bool("signals.personalise_default")
	if userID == "" {
		return def, nil
	}
	var on *bool
	if err := s.Pool.QueryRow(ctx, `SELECT personalise FROM users WHERE id::text = $1`, userID).Scan(&on); err != nil {
		if err == pgx.ErrNoRows {
			return def, nil
		}
		return false, err
	}
	if on == nil {
		return def, nil
	}
	return *on, nil
}
