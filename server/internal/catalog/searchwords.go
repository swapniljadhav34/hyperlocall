package catalog

import (
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// Search words (G13): Hindi, Marathi and Hinglish words a search is widened with before the
// trigram match (doodh → milk). The Control room keeps the list.

// SearchWord is one word and what it means.
type SearchWord struct {
	Word  string   `json:"word"`
	Means []string `json:"means"`
	Lang  string   `json:"lang"`
}

var searchWordLangs = []string{"hi", "mr", "en", "hinglish"}

func (s *Service) searchWordRoutes(mux *http.ServeMux) {
	edit := perms.AdminRoute(s.Tokens, perms.AdminCatalogEdit)
	mux.Handle("GET /v1/admin/search-words", edit(http.HandlerFunc(s.listSearchWords)))
	mux.Handle("PUT /v1/admin/search-words/{word}", edit(http.HandlerFunc(s.putSearchWord)))
	mux.Handle("DELETE /v1/admin/search-words/{word}", edit(http.HandlerFunc(s.deleteSearchWord)))
}

// listSearchWords lists the words (?q= filters by the word or a meaning; ?lang=).
func (s *Service) listSearchWords(w http.ResponseWriter, r *http.Request) {
	q, lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), r.URL.Query().Get("lang")
	rows, err := s.Pool.Query(r.Context(), `SELECT word, means, lang FROM search_words
		WHERE ($1 = '' OR word LIKE '%' || $1 || '%' OR $1 = ANY(means)) AND ($2 = '' OR lang = $2)
		ORDER BY word LIMIT 500`, q, lang)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SearchWord, error) {
		var x SearchWord
		return x, r.Scan(&x.Word, &x.Means, &x.Lang)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"words": list})
}

// cleanSearchWord checks a word and its meanings.
func cleanSearchWord(word string, means []string, lang string) (SearchWord, error) {
	var v httpx.Validator
	out := SearchWord{Word: strings.ToLower(strings.TrimSpace(word)), Lang: lang}
	v.Check(len([]rune(out.Word)) >= 2 && len([]rune(out.Word)) <= 40, "word", "use 2 to 40 letters")
	v.Check(slices.Contains(searchWordLangs, lang), "lang", "choose hi, mr, en or hinglish")
	for _, m := range means {
		if m = strings.ToLower(strings.TrimSpace(m)); m != "" && m != out.Word && !slices.Contains(out.Means, m) {
			out.Means = append(out.Means, m)
		}
	}
	v.Check(len(out.Means) >= 1 && len(out.Means) <= 8, "means", "give 1 to 8 meanings")
	return out, v.Err()
}

// putSearchWord adds or changes a word. Body: {"means": [...], "lang": "hi"}.
func (s *Service) putSearchWord(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Means []string `json:"means"`
		Lang  string   `json:"lang"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sw, err := cleanSearchWord(r.PathValue("word"), req.Means, req.Lang)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	a := auth.MustPrincipal(r)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO search_words (word, means, lang) VALUES ($1, $2, $3)
			ON CONFLICT (word) DO UPDATE SET means = EXCLUDED.means, lang = EXCLUDED.lang`, sw.Word, sw.Means, sw.Lang); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "search_word.save",
			Entity: "search_word", EntityID: sw.Word, After: sw})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sw)
}

// deleteSearchWord removes a word.
func (s *Service) deleteSearchWord(w http.ResponseWriter, r *http.Request) {
	word := strings.ToLower(r.PathValue("word"))
	a := auth.MustPrincipal(r)
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), `DELETE FROM search_words WHERE word = $1`, word)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound("Word not found.")
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: httpx.ClientIP(r, s.TrustProxy), Action: "search_word.delete",
			Entity: "search_word", EntityID: word})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
