package merch

// Campaigns: a named, scheduled umbrella ("Diwali Sale") over promotions, brand funding and a
// #tag; its screen is a CAMPAIGN or FESTIVAL Studio doc. Festivals are campaigns of kind "festival". Notes
// about a campaign go only to customers who opted in to marketing, at most
// merch.push_per_user_per_day a day, and never in quiet hours (the notify engine holds them).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/promo"
)

// JobCampaignPush sends a campaign's note to opted-in customers.
const JobCampaignPush = "merch.campaign_push"

// Campaign is one campaign.
type Campaign struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Kind        string    `json:"kind"`
	TagSlug     *string   `json:"tag_slug"`
	GreetingEN  string    `json:"greeting_en"`
	GreetingHI  string    `json:"greeting_hi"`
	GreetingMR  string    `json:"greeting_mr"`
	CityIDs     []int64   `json:"city_ids"`
	ServiceKeys []string  `json:"service_keys"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	BudgetPaise int64     `json:"budget_paise"`
	Status      string    `json:"status"`
}

// campaignColumns are the columns read into Campaign.
const campaignColumns = `id::text, name, slug, kind, tag_slug, greeting_en, greeting_hi, greeting_mr, city_ids, service_keys, starts_at, ends_at,
	budget_paise, status`

// scanCampaign reads one Campaign.
func scanCampaign(row pgx.CollectableRow) (Campaign, error) {
	var c Campaign
	err := row.Scan(&c.ID, &c.Name, &c.Slug, &c.Kind, &c.TagSlug, &c.GreetingEN, &c.GreetingHI, &c.GreetingMR, &c.CityIDs, &c.ServiceKeys,
		&c.StartsAt, &c.EndsAt, &c.BudgetPaise, &c.Status)
	return c, err
}

// ---------------------------------------------------------------- console

// campaignIn is a campaign as the console sends it.
type campaignIn struct {
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Kind        string    `json:"kind"`
	TagSlug     *string   `json:"tag_slug"`
	GreetingEN  string    `json:"greeting_en"`
	GreetingHI  string    `json:"greeting_hi"`
	GreetingMR  string    `json:"greeting_mr"`
	CityIDs     []int64   `json:"city_ids"`
	ServiceKeys []string  `json:"service_keys"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	BudgetPaise int64     `json:"budget_paise"`
	// Shelves are the festival's opt-in shelves (G8); nil keeps them as they are.
	Shelves []Shelf `json:"shelves,omitempty"`
}

// Shelf is one festival shelf stores may join: its categories (or a saved list), the smallest
// discount a store's festival price must give and the stock a store must have.
type Shelf struct {
	Key           string  `json:"key"`
	Title         string  `json:"title"`
	CategoryIDs   []int64 `json:"category_ids"`
	ListID        string  `json:"list_id,omitempty"`
	MinDiscountBP int     `json:"min_discount_bp"`
	StockFloor    int     `json:"stock_floor"`
}

// checkShelves checks a campaign's shelves.
func checkShelves(shelves []Shelf) error {
	if len(shelves) > 12 {
		return httpx.Unprocessable("bad_shelves", "A campaign has at most 12 shelves.")
	}
	keys := map[string]bool{}
	for _, sh := range shelves {
		if sh.Key == "" || len(sh.Key) > 30 || keys[sh.Key] || len(sh.Title) < 2 || len(sh.Title) > 60 {
			return httpx.Unprocessable("bad_shelves", "Each shelf needs its own short key and a title.")
		}
		keys[sh.Key] = true
		if sh.MinDiscountBP < 0 || sh.MinDiscountBP > 9000 || sh.StockFloor < 0 || len(sh.CategoryIDs) > 30 {
			return httpx.Unprocessable("bad_shelves", "Shelf discount is 0–90% and the stock floor 0 or more.")
		}
	}
	return nil
}

// saveShelves writes a campaign's shelves when they were sent.
func saveShelves(ctx context.Context, q db.Querier, id string, shelves []Shelf) error {
	if shelves == nil {
		return nil
	}
	if err := checkShelves(shelves); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE campaigns SET shelves = $2 WHERE id::text = $1`, id, shelves)
	return err
}

var campaignKinds = []string{"festival", "season", "category", "brand", "store", "clearance"}

// nonSlug is everything a slug may not hold.
var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// newSlug makes a slug from a name with a short random tail, so two sales never clash.
func newSlug(name string) string {
	base := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(base) > 45 {
		base = strings.Trim(base[:45], "-")
	}
	if base == "" {
		base = "sale"
	}
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return base + "-" + hex.EncodeToString(b)
}

// check validates a campaign.
func (in *campaignIn) check() error {
	var v httpx.Validator
	in.Name = v.Text("name", in.Name, 2, 60)
	if in.Slug == "" {
		in.Slug = newSlug(in.Name)
	}
	v.Check(campaignRe.MatchString(in.Slug), "slug", "2 to 60 lower-case letters, digits or -")
	v.Check(slices.Contains(campaignKinds, in.Kind), "kind", "festival, season, category, brand, store or clearance")
	if in.TagSlug != nil {
		t := strings.TrimPrefix(strings.ToLower(*in.TagSlug), "#")
		in.TagSlug = &t
		if t == "" {
			in.TagSlug = nil
		} else {
			v.Check(tagSlug.MatchString(t), "tag_slug", "a tag slug")
		}
	}
	in.GreetingEN = v.Text("greeting_en", in.GreetingEN, 0, 120)
	in.GreetingHI = v.Text("greeting_hi", in.GreetingHI, 0, 120)
	in.GreetingMR = v.Text("greeting_mr", in.GreetingMR, 0, 120)
	v.Check(!in.StartsAt.IsZero() && in.EndsAt.After(in.StartsAt), "ends_at", "after the start")
	v.Check(in.EndsAt.Sub(in.StartsAt) <= 120*24*time.Hour, "ends_at", "at most 120 days")
	v.Check(in.BudgetPaise >= 0, "budget_paise", "not negative")
	v.Check(len(in.CityIDs) <= 50 && len(in.ServiceKeys) <= 30, "city_ids", "too many")
	if in.CityIDs == nil {
		in.CityIDs = []int64{}
	}
	if in.ServiceKeys == nil {
		in.ServiceKeys = []string{}
	}
	return v.Err()
}

// campaignDBError turns database refusals into answers.
func campaignDBError(err error) error {
	switch {
	case db.IsUniqueViolation(err, ""):
		return httpx.Conflict("slug_taken", "Another campaign uses this address; pick another slug.")
	case db.IsCode(err, "23503"):
		return httpx.Unprocessable("bad_tag", "Create the tag first.")
	case db.IsCheckViolation(err):
		return httpx.Unprocessable("bad_campaign", "Check the campaign's dates and name.")
	}
	return err
}

// adminCampaigns lists campaigns (?status=).
func (s *Service) adminCampaigns(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Pool.Query(r.Context(), `SELECT `+campaignColumns+` FROM campaigns WHERE $1 = '' OR status = $1 ORDER BY starts_at DESC LIMIT 300`,
		r.URL.Query().Get("status"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanCampaign)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"campaigns": orEmpty(list)})
}

// insertCampaign stores a new campaign.
func insertCampaign(ctx context.Context, q db.Querier, in campaignIn, status, by string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `INSERT INTO campaigns (name, slug, kind, tag_slug, greeting_en, greeting_hi, greeting_mr, city_ids, service_keys,
		starts_at, ends_at, budget_paise, status, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id::text`,
		in.Name, in.Slug, in.Kind, in.TagSlug, in.GreetingEN, in.GreetingHI, in.GreetingMR, in.CityIDs, in.ServiceKeys, in.StartsAt, in.EndsAt,
		in.BudgetPaise, status, by).Scan(&id)
	if err != nil {
		return id, campaignDBError(err)
	}
	return id, saveShelves(ctx, q, id, in.Shelves)
}

// adminCreateCampaign adds a campaign as a draft (approve it to go live).
func (s *Service) adminCreateCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in campaignIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var id string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		if id, err = insertCampaign(r.Context(), tx, in, "draft", "admin:"+a.ID); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "create", Entity: "campaign", EntityID: id, After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "slug": in.Slug, "status": "draft"})
}

// adminUpdateCampaign changes a campaign (its status stays).
func (s *Service) adminUpdateCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in campaignIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := in.check(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `UPDATE campaigns SET name = $2, slug = $3, kind = $4, tag_slug = $5, greeting_en = $6, greeting_hi = $7,
			greeting_mr = $8, city_ids = $9, service_keys = $10, starts_at = $11, ends_at = $12, budget_paise = $13, updated_at = now() WHERE id::text = $1`,
			id, in.Name, in.Slug, in.Kind, in.TagSlug, in.GreetingEN, in.GreetingHI, in.GreetingMR, in.CityIDs, in.ServiceKeys, in.StartsAt, in.EndsAt, in.BudgetPaise)
		if err != nil {
			return campaignDBError(err)
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Campaign not found.")
		}
		if err := saveShelves(r.Context(), tx, id, in.Shelves); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "update", Entity: "campaign", EntityID: id, After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.campaignChanged(r.Context(), id)
	w.WriteHeader(http.StatusNoContent)
}

// campaignChanged re-prices the campaign's promotions' offers and drops cached pages.
func (s *Service) campaignChanged(ctx context.Context, id string) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM promotions WHERE campaign_id::text = $1`, id)
	if err == nil {
		ids, _ := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, pid := range ids {
			_ = promo.MarkStale(ctx, s.Pool, pid)
		}
	}
	promo.Invalidate()
	s.Changed(ctx)
}

// adminDecideCampaign approves, pauses or ends a campaign.
func (s *Service) adminDecideCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	decision := r.PathValue("decision")
	status, ok := map[string]string{"approve": "approved", "pause": "paused", "end": "ended"}[decision]
	if !ok {
		httpx.WriteError(w, r, httpx.NotFound("Unknown decision."))
		return
	}
	id := r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var cur string
		var ends time.Time
		var tag *string
		if err := tx.QueryRow(r.Context(), `SELECT status, ends_at, tag_slug FROM campaigns WHERE id::text = $1 FOR UPDATE`, id).Scan(&cur, &ends, &tag); err != nil {
			return firstErr(nilIfNoRows(err), httpx.NotFound("Campaign not found."))
		}
		if status == "approved" {
			if !ends.After(time.Now()) {
				return httpx.Unprocessable("campaign_over", "This campaign's end date has passed.")
			}
			if tag != nil {
				var active bool
				if err := tx.QueryRow(r.Context(), `SELECT is_active FROM tags WHERE slug = $1`, *tag).Scan(&active); err != nil || !active {
					return firstErr(nilIfNoRows(err), httpx.Unprocessable("tag_off", "Switch the campaign's tag on first."))
				}
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE campaigns SET status = $2, updated_at = now() WHERE id::text = $1`, id, status); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: decision, Entity: "campaign", EntityID: id,
			Before: map[string]any{"status": cur}, After: map[string]any{"status": status}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.campaignChanged(r.Context(), id)
	w.WriteHeader(http.StatusNoContent)
}

// pushPayload is a campaign note waiting to be sent.
type pushPayload struct {
	CampaignID string `json:"campaign_id"`
	Title      string `json:"title"`
	Body       string `json:"body"`
}

// adminNotifyCampaign queues a note about a live campaign to customers who opted in to marketing.
// Body: {"title":"…","body":"…"}.
func (s *Service) adminNotifyCampaign(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	var in pushPayload
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	in.Title = v.Text("title", in.Title, 2, 60)
	in.Body = v.Text("body", in.Body, 2, 160)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.CampaignID = r.PathValue("id")
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var live bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM campaigns WHERE id::text = $1 AND status = 'approved' AND starts_at <= now() AND ends_at > now())`,
			in.CampaignID).Scan(&live); err != nil {
			return err
		}
		if !live {
			return httpx.Conflict("campaign_not_live", "Send notes only while the campaign is live.")
		}
		if err := jobs.Enqueue(r.Context(), tx, JobCampaignPush, in, jobs.Dedupe("campaign_push:"+in.CampaignID+":"+time.Now().Format("2006-01-02T15"))); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "notify", Entity: "campaign",
			EntityID: in.CampaignID, After: in})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// CampaignPush is the job that sends a campaign note: only to customers whose latest marketing
// answer is yes, in the campaign's cities, at most merch.push_per_user_per_day campaign notes a day.
func (s *Service) CampaignPush(ctx context.Context, raw json.RawMessage) error {
	var in pushPayload
	if err := json.Unmarshal(raw, &in); err != nil {
		return jobs.Permanent(err)
	}
	var slug string
	var cities []int64
	var keys []string
	err := s.Pool.QueryRow(ctx, `SELECT slug, city_ids, service_keys FROM campaigns WHERE id::text = $1 AND status = 'approved' AND ends_at > now()`,
		in.CampaignID).Scan(&slug, &cities, &keys)
	if db.IsNoRows(err) {
		return nil // paused or over meanwhile: send nothing
	}
	if err != nil {
		return err
	}
	rows, err := s.Pool.Query(ctx, `SELECT u.id::text FROM users u
		WHERE u.deleted_at IS NULL AND NOT u.is_blocked
		AND (SELECT c.granted FROM consents c WHERE c.user_id = u.id AND c.purpose = 'marketing' ORDER BY c.id DESC LIMIT 1)
		AND (cardinality($1::bigint[]) = 0 OR EXISTS (SELECT 1 FROM orders o JOIN stores st ON st.id = o.store_id
			WHERE o.user_id = u.id AND st.city_id = ANY($1)))
		LIMIT 20000`, cities)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	service := ""
	if len(keys) == 1 {
		service = keys[0] // a note about one service is never sent to someone who cannot see it
	}
	limit := s.Settings.Int(promo.SettingPushPerUserPerDay)
	day := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("20060102")
	for _, u := range users {
		if s.Cache != nil {
			n, err := s.Cache.Incr(ctx, "merch:push:"+day+":"+u, 26*time.Hour)
			if err != nil || n > limit {
				continue
			}
		}
		if err := s.Notify.Send(ctx, s.Pool, u, auth.KindCustomer, notify.Note{Kind: "campaign", Title: in.Title, Body: in.Body,
			Data: map[string]string{"route": "/campaigns/" + slug}, Service: service, Collapse: "campaign:" + in.CampaignID}); err != nil {
			return err
		}
	}
	return nil
}
