package merch

// Measurement: the apps send batched views, clicks and adds of tags, promotions, campaigns and paid
// placements, keyed by a device id that is hashed with a server key before anything is kept. Clicks
// are kept for merch.attribution_days only, to credit orders; everything else is a daily count.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/ads"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/promo"
)

// JobCleanup deletes clicks older than the attribution window.
const JobCleanup = "merch.cleanup"

// eventIn is one event from the app.
type eventIn struct {
	// Kind is view, click or add.
	Kind string `json:"kind"`
	// Entity is hero, section, ad, tag, promotion or campaign.
	Entity string `json:"entity"`
	ID     string `json:"id"`
	Slot   string `json:"slot"`
	// Token is the ad token of a paid placement (entity "ad").
	Token string `json:"token"`
	// ProductID is the product added (kind "add"), for trending tags.
	ProductID string `json:"product_id"`
}

// eventsIn is POST /v1/events.
type eventsIn struct {
	// Device is the app's install id (or its own hash of it); only an HMAC of it is kept.
	Device string    `json:"device"`
	Events []eventIn `json:"events"`
}

var (
	eventKinds    = []string{"view", "click", "add"}
	eventEntities = []string{"ad", "tag", "promotion", "campaign"}
	slotRe        = regexp60()
)

// regexp60 is a short slot name pattern ("home", "category:12", "search").
func regexp60() func(string) bool {
	return func(s string) bool {
		if len(s) > 60 {
			return false
		}
		for _, r := range s {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == ':' || r == '_' || r == '-') {
				return false
			}
		}
		return true
	}
}

// events takes a batch of up to 50 events. Repeats are counted once (a view once per hour, a click
// once per minute, per device); a device sending too much is slowed down.
func (s *Service) events(w http.ResponseWriter, r *http.Request) {
	var in eventsIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.Device = strings.TrimSpace(in.Device)
	if in.Device == "" || len(in.Device) > 128 || len(in.Events) == 0 || len(in.Events) > 50 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_events", "Send a device id and 1 to 50 events."))
		return
	}
	ctx := r.Context()
	device := s.hashDevice(in.Device)
	if s.Cache != nil {
		if n, err := s.Cache.Incr(ctx, "merch:ev:rate:"+device, time.Hour); err == nil && n > 60 {
			httpx.WriteError(w, r, &httpx.Error{Status: http.StatusTooManyRequests, Code: "slow_down", Message: "Too many events."})
			return
		}
	}
	known, err := s.knownEntities(ctx, in.Events)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	accepted := 0
	for _, e := range in.Events {
		if !slices.Contains(eventKinds, e.Kind) || !slices.Contains(eventEntities, e.Entity) || !slotRe(e.Slot) || len(e.ID) > 64 {
			continue
		}
		id := e.ID
		if e.Entity == "ad" {
			if s.AdEvent == nil || e.Kind == "add" {
				continue
			}
			kind := "impression"
			if e.Kind == "click" {
				kind = "click"
			}
			campaign, err := s.AdEvent(ctx, device, kind, e.Slot, e.Token)
			if err != nil && !errors.Is(err, ads.ErrBadToken) {
				slog.Warn("ad event not counted", "err", err)
			}
			if err != nil || campaign == "" {
				continue // a bad or expired token counts nothing
			}
			id = campaign
		} else if !known[e.Entity+":"+id] {
			continue
		}
		if !s.firstTime(ctx, device, e, id) {
			continue
		}
		if err := s.count(ctx, e.Entity, id, e.Kind); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if e.Kind == "click" && e.Entity == "ad" {
			if _, err := s.Pool.Exec(ctx, `INSERT INTO merch_clicks (device_hash, entity_kind, entity_id) VALUES ($1, $2, $3)`, device, e.Entity, id); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		}
		if e.Kind == "add" && uuidRe.MatchString(e.ProductID) {
			if err := s.tagsAdded(ctx, e.ProductID); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		}
		accepted++
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]any{"accepted": accepted})
}

// knownEntities checks which ids in a batch exist (counts for made-up ids are not kept).
func (s *Service) knownEntities(ctx context.Context, events []eventIn) (map[string]bool, error) {
	ids := map[string][]string{}
	for _, e := range events {
		ids[e.Entity] = append(ids[e.Entity], e.ID)
	}
	tables := map[string]string{
		"tag":       `SELECT slug FROM tags WHERE slug = ANY($1)`,
		"promotion": `SELECT id::text FROM promotions WHERE id::text = ANY($1)`,
		"campaign":  `SELECT id::text FROM campaigns WHERE id::text = ANY($1)`}
	out := map[string]bool{}
	for entity, list := range ids {
		sql, ok := tables[entity]
		if !ok {
			continue
		}
		rows, err := s.Pool.Query(ctx, sql, list)
		if err != nil {
			return nil, err
		}
		found, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		for _, id := range found {
			out[entity+":"+id] = true
		}
	}
	return out, nil
}

// firstTime reports whether this event is new for the device (a view per hour, a click per minute).
func (s *Service) firstTime(ctx context.Context, device string, e eventIn, id string) bool {
	if s.Cache == nil || e.Kind == "add" {
		return true
	}
	window := time.Hour
	if e.Kind == "click" {
		window = time.Minute
	}
	key := "merch:ev:" + e.Kind + ":" + device + ":" + e.Entity + ":" + id + ":" + e.Slot + ":" + strconv.FormatInt(time.Now().Unix()/int64(window.Seconds()), 10)
	n, err := s.Cache.Incr(ctx, key, window+time.Minute)
	return err != nil || n == 1
}

// istDay is today's date in India time.
func istDay(t time.Time) string {
	return t.In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
}

// count adds one view, click or add to today's numbers.
func (s *Service) count(ctx context.Context, entity, id, kind string) error {
	col := map[string]string{"view": "views", "click": "clicks", "add": "adds"}[kind]
	_, err := s.Pool.Exec(ctx, `INSERT INTO merch_stats_daily (entity_kind, entity_id, day, `+col+`) VALUES ($1, $2, $3::date, 1)
		ON CONFLICT (entity_kind, entity_id, day) DO UPDATE SET `+col+` = merch_stats_daily.`+col+` + 1`, entity, id, istDay(time.Now()))
	return err
}

// AfterPlace credits a new order to what led to it: the promotions it used (and their campaigns),
// and the ads clicked on this device within merch.attribution_days. It runs
// inside the order's transaction, in a savepoint: a problem here never stops an order.
func (s *Service) AfterPlace(ctx context.Context, tx pgx.Tx, orderID, deviceHash string) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err := s.attribute(ctx, sp, orderID, deviceHash); err != nil {
		slog.Warn("order attribution skipped", "order", orderID, "err", err)
		return sp.Rollback(ctx)
	}
	return sp.Commit(ctx)
}

// attribute records an order's conversions and adds them to today's numbers.
func (s *Service) attribute(ctx context.Context, tx pgx.Tx, orderID, deviceHash string) error {
	var revenue int64
	if err := tx.QueryRow(ctx, `SELECT item_total_paise FROM orders WHERE id::text = $1`, orderID).Scan(&revenue); err != nil {
		return err
	}
	type credit struct{ kind, id string }
	var credits []credit
	rows, err := tx.Query(ctx, `SELECT u.promotion_id::text, coalesce(p.campaign_id::text, '') FROM promotion_uses u JOIN promotions p ON p.id = u.promotion_id
		WHERE u.order_id::text = $1`, orderID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid, cid string
		if err := rows.Scan(&pid, &cid); err != nil {
			rows.Close()
			return err
		}
		credits = append(credits, credit{"promotion", pid})
		if cid != "" {
			credits = append(credits, credit{"campaign", cid})
		}
	}
	rows.Close()
	if deviceHash != "" {
		days := s.Settings.Int(promo.SettingAttributionDays)
		crows, err := tx.Query(ctx, `SELECT DISTINCT entity_kind, entity_id FROM merch_clicks WHERE device_hash = $1
			AND clicked_at > now() - make_interval(days => $2::int)`, s.hashDevice(deviceHash), days)
		if err != nil {
			return err
		}
		for crows.Next() {
			var c credit
			if err := crows.Scan(&c.kind, &c.id); err != nil {
				crows.Close()
				return err
			}
			credits = append(credits, c)
		}
		crows.Close()
	}
	day := istDay(time.Now())
	for _, c := range credits {
		tag, err := tx.Exec(ctx, `INSERT INTO merch_conversions (order_id, entity_kind, entity_id, revenue_paise) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, orderID, c.kind, c.id, revenue)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merch_stats_daily (entity_kind, entity_id, day, orders, revenue_paise) VALUES ($1, $2, $3::date, 1, $4)
			ON CONFLICT (entity_kind, entity_id, day) DO UPDATE SET orders = merch_stats_daily.orders + 1,
			revenue_paise = merch_stats_daily.revenue_paise + EXCLUDED.revenue_paise`, c.kind, c.id, day, revenue); err != nil {
			return err
		}
	}
	return nil
}

// AfterCancel takes a cancelled order's conversions back off the numbers of the day they were made.
func (s *Service) AfterCancel(ctx context.Context, tx pgx.Tx, orderID string) error {
	rows, err := tx.Query(ctx, `UPDATE merch_conversions SET reversed_at = now() WHERE order_id::text = $1 AND reversed_at IS NULL
		RETURNING entity_kind, entity_id, revenue_paise, to_char(created_at AT TIME ZONE 'Asia/Kolkata', 'YYYY-MM-DD')`, orderID)
	if err != nil {
		return err
	}
	type back struct {
		kind, id, day string
		revenue       int64
	}
	var list []back
	for rows.Next() {
		var b back
		if err := rows.Scan(&b.kind, &b.id, &b.revenue, &b.day); err != nil {
			rows.Close()
			return err
		}
		list = append(list, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, b := range list {
		if _, err := tx.Exec(ctx, `UPDATE merch_stats_daily SET orders = GREATEST(orders - 1, 0), revenue_paise = GREATEST(revenue_paise - $4, 0)
			WHERE entity_kind = $1 AND entity_id = $2 AND day = $3::date`, b.kind, b.id, b.day, b.revenue); err != nil {
			return err
		}
	}
	return nil
}

// Cleanup deletes clicks older than the attribution window (they are kept for nothing else).
func (s *Service) Cleanup(ctx context.Context, _ json.RawMessage) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM merch_clicks WHERE clicked_at < now() - make_interval(days => $1::int)`,
		s.Settings.Int(promo.SettingAttributionDays))
	return err
}

// reportNames reads the names of report rows.
var reportNames = map[string]string{
	"promotion": `SELECT id::text, title_en FROM promotions WHERE id::text = ANY($1)`,
	"campaign":  `SELECT id::text, name FROM campaigns WHERE id::text = ANY($1)`,
	"ad":        `SELECT id::text, name FROM ad_campaigns WHERE id::text = ANY($1)`,
	"tag":       `SELECT slug, '#' || slug FROM tags WHERE slug = ANY($1)`,
}

// reportCosts is what each row cost in the range: funded discounts for promotions and campaigns,
// charges for ads ($2 from, $3 to).
var reportCosts = map[string]string{
	"promotion": `SELECT promotion_id::text, sum(discount_paise) FROM promotion_uses WHERE promotion_id::text = ANY($1) AND reversed_at IS NULL
		AND created_at >= $2 AND created_at < $3 GROUP BY 1`,
	"campaign": `SELECT p.campaign_id::text, sum(u.discount_paise) FROM promotion_uses u JOIN promotions p ON p.id = u.promotion_id
		WHERE p.campaign_id::text = ANY($1) AND u.reversed_at IS NULL AND u.created_at >= $2 AND u.created_at < $3 GROUP BY 1`,
	"ad": `SELECT campaign_id::text, sum(amount_paise) FROM ad_charges WHERE campaign_id::text = ANY($1) AND created_at >= $2 AND created_at < $3 GROUP BY 1`,
}

// adminReport answers GET /v1/admin/merch/report?kind=promotion|campaign|ad|tag&from=&to=:
// views, clicks, adds, orders, revenue, discount or ad cost and ROI per item. Totals only.
func (s *Service) adminReport(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	names, ok := reportNames[kind]
	if !ok {
		httpx.WriteError(w, r, httpx.BadRequest("bad_kind", "kind is promotion, campaign, ad or tag"))
		return
	}
	from, to, err := reportRange(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ctx := r.Context()
	rows, err := s.Pool.Query(ctx, `SELECT entity_id, sum(views), sum(clicks), sum(adds), sum(orders), sum(revenue_paise) FROM merch_stats_daily
		WHERE entity_kind = $1 AND day >= $2::date AND day < $3::date GROUP BY entity_id ORDER BY 6 DESC, 2 DESC LIMIT 300`,
		kind, istDay(from), istDay(to))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type line struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Views        int64  `json:"views"`
		Clicks       int64  `json:"clicks"`
		Adds         int64  `json:"adds"`
		Orders       int64  `json:"orders"`
		RevenuePaise int64  `json:"revenue_paise"`
		CostPaise    int64  `json:"cost_paise"`
		// CTRBP is clicks per view and ROIBP is (revenue − cost) / cost, both in basis points.
		CTRBP *int64 `json:"ctr_bp,omitempty"`
		ROIBP *int64 `json:"roi_bp,omitempty"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
		var l line
		err := row.Scan(&l.ID, &l.Views, &l.Clicks, &l.Adds, &l.Orders, &l.RevenuePaise)
		return l, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ids := make([]string, 0, len(list))
	for _, l := range list {
		ids = append(ids, l.ID)
	}
	nameOf, err := s.pairs(ctx, names, ids)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	costOf := map[string]int64{}
	if sql, ok := reportCosts[kind]; ok {
		crows, err := s.Pool.Query(ctx, sql, ids, from, to)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		for crows.Next() {
			var id string
			var cost int64
			if err := crows.Scan(&id, &cost); err != nil {
				crows.Close()
				httpx.WriteError(w, r, err)
				return
			}
			costOf[id] = cost
		}
		crows.Close()
	}
	for i := range list {
		l := &list[i]
		l.Name, l.CostPaise = nameOf[l.ID], costOf[l.ID]
		if l.Views > 0 {
			ctr := l.Clicks * 10_000 / l.Views
			l.CTRBP = &ctr
		}
		if l.CostPaise > 0 {
			roi := (l.RevenuePaise - l.CostPaise) * 10_000 / l.CostPaise
			l.ROIBP = &roi
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"kind": kind, "from": from, "to": to, "rows": orEmpty(list)})
}

// pairs reads (id, text) pairs into a map.
func (s *Service) pairs(ctx context.Context, sql string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.Pool.Query(ctx, sql, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}
