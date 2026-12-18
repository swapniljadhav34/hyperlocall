package delivery

// Cash on delivery (5.16.3): the pilot collects the bill in cash and hands it to the store, which
// confirms "money reached the store" or says "not received" (support then follows the lost-cash
// process). Cash for the platform's own services (parcels) is deposited with the platform, and
// finance confirms it against the bank. Cash counts against the pilot's cash limit until confirmed.

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/ledger"
	"hyperlocall/internal/perms"
)

// heldSQL is the cash a pilot holds: collections not yet covered by a confirmed deposit ($1 = pilot).
const heldSQL = `SELECT coalesce(sum(c.amount_paise), 0) FROM cash_collections c LEFT JOIN cash_deposits d ON d.id = c.deposit_id
	WHERE c.pilot_id::text = $1 AND (c.deposit_id IS NULL OR d.status <> 'confirmed')`

// myCash shows the pilot's pocket: cash held against the limit, by store, and recent deposits.
func (s *Service) myCash(w http.ResponseWriter, r *http.Request) {
	id := auth.MustPrincipal(r).ID
	var held int64
	if err := s.Pool.QueryRow(r.Context(), heldSQL, id).Scan(&held); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Cash for the platform shows as "platform" (deposited with the platform, not a store).
	rows, err := s.Pool.Query(r.Context(), `SELECT coalesce(c.store_id::text, 'platform'), coalesce(s.name, 'HyperLocall'), sum(c.amount_paise), count(*)
		FROM cash_collections c LEFT JOIN stores s ON s.id = c.store_id
		WHERE c.pilot_id::text = $1 AND c.deposit_id IS NULL GROUP BY c.store_id, s.name ORDER BY 2`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	byStore, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var store, name string
		var amount int64
		var n int
		err := row.Scan(&store, &name, &amount, &n)
		return map[string]any{"store_id": store, "store_name": name, "amount_paise": amount, "orders": n}, err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	deposits, err := s.deposits(r, `d.pilot_id::text = $1`, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	limit := s.Settings.Int("pilots.cash_limit_paise")
	// cod_blocked: no new cash-on-delivery job is offered or assigned until the pilot deposits.
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"held_paise": held, "limit_paise": limit, "limit_reached": held >= limit, "cod_blocked": held >= limit,
		"to_deposit": byStore, "deposits": deposits})
}

// deposits lists cash deposits matching where (with one parameter), newest first.
func (s *Service) deposits(r *http.Request, where string, arg any) ([]map[string]any, error) {
	rows, err := s.Pool.Query(r.Context(), `SELECT d.id::text, d.pilot_id::text, split_part(p.name, ' ', 1), d.store_id::text, coalesce(s.name, 'HyperLocall'),
			d.amount_paise, d.status, d.note, d.created_at, d.decided_at
		FROM cash_deposits d JOIN pilots p ON p.user_id = d.pilot_id LEFT JOIN stores s ON s.id = d.store_id
		WHERE `+where+` ORDER BY d.created_at DESC LIMIT 100`, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id, pilot, pilotName, store, storeName, status, note string
		var amount int64
		var created time.Time
		var decided *time.Time
		var storePtr *string
		err := row.Scan(&id, &pilot, &pilotName, &storePtr, &storeName, &amount, &status, &note, &created, &decided)
		if storePtr != nil {
			store = *storePtr
		}
		return map[string]any{"id": id, "pilot_id": pilot, "pilot_first_name": pilotName, "store_id": store, "store_name": storeName,
			"amount_paise": amount, "status": status, "note": note, "created_at": created, "decided_at": decided}, err
	})
}

// createDeposit records that the pilot handed a store all the cash collected for it. The amount is
// worked out by the server from the collections, never sent by the app. Body: {"store_id": "..."}.
func (s *Service) createDeposit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StoreID string `json:"store_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// "platform" is a deposit to the platform (its bank or office) for platform services.
	if req.StoreID != "platform" && !uuidPattern.MatchString(req.StoreID) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_store", "Choose the store you handed the cash to."))
		return
	}
	store := req.StoreID
	if store == "platform" {
		store = ""
	}
	id := auth.MustPrincipal(r).ID
	var depositID string
	var amount int64
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext('cash:' || $1))`, id); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `SELECT coalesce(sum(amount_paise), 0) FROM cash_collections WHERE pilot_id::text = $1
			AND coalesce(store_id::text, '') = $2 AND deposit_id IS NULL`, id, store).Scan(&amount); err != nil {
			return err
		}
		if amount == 0 {
			return httpx.Conflict("nothing_to_deposit", "You hold no cash for this store.")
		}
		if err := tx.QueryRow(r.Context(), `INSERT INTO cash_deposits (pilot_id, store_id, amount_paise) VALUES ($1, nullif($2, '')::uuid, $3) RETURNING id::text`,
			id, store, amount).Scan(&depositID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `UPDATE cash_collections SET deposit_id = $3 WHERE pilot_id::text = $1 AND coalesce(store_id::text, '') = $2 AND deposit_id IS NULL`,
			id, store, depositID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if store != "" {
		s.RT.Publish(r.Context(), "store:"+store, "cash.deposit", map[string]any{"deposit_id": depositID, "amount_paise": amount})
	} else {
		s.RT.Publish(r.Context(), "admin:live", "cash.deposit", map[string]any{"deposit_id": depositID, "amount_paise": amount})
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"deposit_id": depositID, "amount_paise": amount})
}

// storeDeposits lists cash deposits made to the caller's store.
func (s *Service) storeDeposits(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := s.deposits(r, `d.store_id::text = $1`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deposits": list})
}

// decideDeposit is the store owner or manager confirming the cash arrived ("confirm") or saying it
// did not ("dispute", which goes to support). Body: {"note": "..."}.
func (s *Service) decideDeposit(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireStoreRole(p, perms.RoleOwner, perms.RoleManager); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	next := map[string]string{"confirm": "confirmed", "dispute": "disputed"}[r.PathValue("decision")]
	if next == "" {
		httpx.WriteError(w, r, httpx.NotFound("No such decision."))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id := r.PathValue("id")
	var pilotID string
	var amount int64
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `UPDATE cash_deposits SET status = $3, note = $4, decided_by = $5, decided_at = now()
			WHERE id::text = $1 AND store_id::text = $2 AND status = 'pending' RETURNING pilot_id::text, amount_paise`,
			id, p.StoreID, next, truncate(req.Note, 300), "user:"+p.ID).Scan(&pilotID, &amount)
		if db.IsNoRows(err) {
			return httpx.NotFound("No open deposit found.")
		}
		if err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: next, Entity: "cash_deposit", EntityID: id,
			After: map[string]any{"amount_paise": amount}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "pilot:"+pilotID, "cash.deposit", map[string]any{"deposit_id": id, "status": next})
	if next == "disputed" {
		s.RT.Publish(r.Context(), "admin:live", "cash.disputed", map[string]any{"deposit_id": id, "amount_paise": amount})
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminDeposits lists disputed (or, with ?status=, other) cash deposits for finance and support.
func (s *Service) adminDeposits(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "pending" && status != "confirmed" {
		status = "disputed"
	}
	list, err := s.deposits(r, `d.status = $1`, status)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deposits": list})
}

// financeDecideDeposit is finance confirming a pilot's cash deposit to the platform against the bank
// ("confirm", with the bank's reference) or recording that it did not arrive ("dispute"). A
// confirmed deposit moves the money from the pilot's pocket to the platform's bank in the ledger.
// Body: {"note":"bank reference or reason"}.
func (s *Service) financeDecideDeposit(w http.ResponseWriter, r *http.Request) {
	a := auth.MustPrincipal(r)
	next := map[string]string{"confirm": "confirmed", "dispute": "disputed"}[r.PathValue("decision")]
	if next == "" {
		httpx.WriteError(w, r, httpx.NotFound("No such decision."))
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len([]rune(strings.TrimSpace(req.Note))) < 3 {
		httpx.WriteError(w, r, httpx.Unprocessable("note_needed", "Write the bank's reference (or what went wrong)."))
		return
	}
	id := r.PathValue("id")
	var pilotID string
	var amount int64
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `UPDATE cash_deposits SET status = $2, note = $3, decided_by = $4, decided_at = now()
			WHERE id::text = $1 AND store_id IS NULL AND status = 'pending' RETURNING pilot_id::text, amount_paise`,
			id, next, truncate(req.Note, 300), "admin:"+a.ID).Scan(&pilotID, &amount)
		if db.IsNoRows(err) {
			return httpx.NotFound("No open platform deposit found.")
		}
		if err != nil {
			return err
		}
		if next == "confirmed" {
			if _, err := ledger.Post(r.Context(), tx, "", ledger.Entry{Account: ledger.Bank, AmountPaise: amount, Memo: "pilot cash deposited"},
				ledger.Entry{Account: ledger.PilotCash(pilotID), AmountPaise: -amount, Memo: "pilot cash deposited"}); err != nil {
				return err
			}
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: a.Actor(), IP: s.ip(r), Action: next, Entity: "cash_deposit", EntityID: id,
			After: map[string]any{"amount_paise": amount, "note": req.Note}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.RT.Publish(r.Context(), "pilot:"+pilotID, "cash.deposit", map[string]any{"deposit_id": id, "status": next})
	w.WriteHeader(http.StatusNoContent)
}
