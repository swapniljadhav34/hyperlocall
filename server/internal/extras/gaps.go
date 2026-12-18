package extras

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
)

// searchGaps answers GET /v1/admin/studio/search-gaps?days=7: per zone, the terms with the most
// zero-result searches from at least 5 devices, so the buying team knows what to stock.
func (s *Service) searchGaps(w http.ResponseWriter, r *http.Request) {
	days := httpx.QueryInt(r, "days", 7, 1, 90)
	rows, err := s.Pool.Query(r.Context(), `SELECT t.zone_id, z.name, t.term, sum(t.results_zero)::int, sum(t.searches)::int, max(t.devices)
		FROM search_terms_daily t JOIN zones z ON z.id = t.zone_id
		WHERE t.day >= (now() AT TIME ZONE 'Asia/Kolkata')::date - $1::int
		GROUP BY 1, 2, 3 HAVING max(t.devices) >= 5 AND sum(t.results_zero) > 0
		ORDER BY 4 DESC, 5 DESC LIMIT 300`, days)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type gap struct {
		ZoneID      int64  `json:"zone_id"`
		Zone        string `json:"zone"`
		Term        string `json:"term"`
		ResultsZero int    `json:"results_zero"`
		Searches    int    `json:"searches"`
		Devices     int    `json:"devices"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (gap, error) {
		var g gap
		return g, row.Scan(&g.ZoneID, &g.Zone, &g.Term, &g.ResultsZero, &g.Searches, &g.Devices)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"days": days, "gaps": list})
}
