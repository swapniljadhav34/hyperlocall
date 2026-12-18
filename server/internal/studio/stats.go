package studio

// Block stats for the Studio's Stats tab: seen, clicks and adds per day from block_stats_daily
// (filled hourly by signals.rollup), with click and add rates in basis points.

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hyperlocall/internal/httpx"
)

// DayStat is one block's day.
type DayStat struct {
	Day         string `json:"day"`
	Seen        int    `json:"seen"`
	Clicks      int    `json:"clicks"`
	Adds        int    `json:"adds"`
	ClickRateBP int    `json:"click_rate_bp"`
	AddRateBP   int    `json:"add_rate_bp"`
}

// BlockStats is one block's days and totals.
type BlockStats struct {
	BlockID string    `json:"block_id"`
	Days    []DayStat `json:"days"`
	Total   DayStat   `json:"total"`
}

// rateBP is part/whole in basis points (0 when nothing was seen).
func rateBP(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return part * 10000 / whole
}

// stats answers GET /v1/admin/studio/stats?slug&scope&block=a,b&days=7 (up to 4 blocks, so a
// test's variants show side by side). Signals name a screen by its slug (page) and scope (ref).
func (s *Service) stats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, ref := q.Get("slug"), q.Get("scope")
	if ref == "" {
		ref = ScopeGlobal
	}
	if !slugRe.MatchString(page) || (ref != ScopeGlobal && !uuidRe.MatchString(ref)) {
		httpx.WriteError(w, r, httpx.BadRequest("bad_page", "Choose a page."))
		return
	}
	var ids []string
	for _, id := range strings.Split(q.Get("block"), ",") {
		if id = strings.TrimSpace(id); id != "" && len(id) <= 40 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > 4 {
		httpx.WriteError(w, r, httpx.BadRequest("bad_block", "Choose 1 to 4 blocks."))
		return
	}
	days, _ := strconv.Atoi(q.Get("days"))
	if days <= 0 || days > 90 {
		days = 7
	}
	from := time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	rows, err := s.Pool.Query(r.Context(), `SELECT block_id, day::text, seen, clicks, adds FROM block_stats_daily
		WHERE page = $1 AND ref = $2 AND block_id = ANY($3::text[]) AND day >= $4::date ORDER BY block_id, day`, page, ref, ids, from)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	byID := map[string]*BlockStats{}
	out := make([]*BlockStats, 0, len(ids))
	for _, id := range ids {
		b := &BlockStats{BlockID: id, Days: []DayStat{}}
		byID[id] = b
		out = append(out, b)
	}
	for rows.Next() {
		var id string
		var d DayStat
		if err := rows.Scan(&id, &d.Day, &d.Seen, &d.Clicks, &d.Adds); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		d.ClickRateBP, d.AddRateBP = rateBP(d.Clicks, d.Seen), rateBP(d.Adds, d.Seen)
		b := byID[id]
		b.Days = append(b.Days, d)
		b.Total.Seen += d.Seen
		b.Total.Clicks += d.Clicks
		b.Total.Adds += d.Adds
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	for _, b := range out {
		b.Total.ClickRateBP, b.Total.AddRateBP = rateBP(b.Total.Clicks, b.Total.Seen), rateBP(b.Total.Adds, b.Total.Seen)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"blocks": out})
}
