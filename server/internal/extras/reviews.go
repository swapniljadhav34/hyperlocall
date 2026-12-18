package extras

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/sentinel"
)

// reviewItem is one review as the app shows it: never a name, text scrubbed of personal details.
type reviewItem struct {
	Rating    int       `json:"rating"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	Verified  bool      `json:"verified"`
}

// reviews answers GET /v1/products/{id}/reviews?cursor: the star summary and a page of visible
// reviews (every review comes from a delivered order, so each is a verified purchase).
func (s *Service) reviews(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidLike(id) {
		httpx.WriteError(w, r, httpx.NotFound("Product not found."))
		return
	}
	ctx := r.Context()
	var stars [5]int
	rows, err := s.Pool.Query(ctx, `SELECT rating, count(*) FROM reviews WHERE target_type = 'product' AND target_id = $1 AND status = 'visible' GROUP BY rating`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	total, sum := 0, 0
	for rows.Next() {
		var rating, n int
		if err := rows.Scan(&rating, &n); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		if rating >= 1 && rating <= 5 {
			stars[5-rating] = n
			total += n
			sum += rating * n
		}
	}
	rows.Close()
	avg := 0
	if total > 0 {
		avg = sum * 100 / total
	}
	before := time.Now().Add(time.Hour)
	if c := r.URL.Query().Get("cursor"); c != "" {
		if ns, err := strconv.ParseInt(c, 10, 64); err == nil {
			before = time.Unix(0, ns)
		}
	}
	list, err := s.Pool.Query(ctx, `SELECT rating, body, created_at FROM reviews WHERE target_type = 'product' AND target_id = $1 AND status = 'visible'
		AND created_at < $2 ORDER BY created_at DESC LIMIT 21`, id, before)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := pgx.CollectRows(list, func(row pgx.CollectableRow) (reviewItem, error) {
		var it reviewItem
		err := row.Scan(&it.Rating, &it.Text, &it.CreatedAt)
		it.Text, it.Verified = sentinel.ScrubPersonal(it.Text), true
		return it, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	next := ""
	if len(items) > 20 {
		items = items[:20]
		next = strconv.FormatInt(items[19].CreatedAt.UnixNano(), 10)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{"rating_x100": avg, "count": total, "stars": stars},
		"items":   items, "next": next,
	})
}

// uuidLike checks the shape of a UUID.
func uuidLike(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
