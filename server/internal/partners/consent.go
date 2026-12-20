package partners

// Owner consent by one-time code (see perms/consent.go). The owner of the current store asks for a
// code for one action and subject, types it, and gets a token that works once, for 10 minutes, on
// the request that commits the money. Every step is written to the append-only consent ledger.

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/perms"
)

// consentTokenTTL is how long a consent token works.
const consentTokenTTL = 10 * time.Minute

// ConsentIn names what the owner approves.
type ConsentIn struct {
	// Action is ads_campaign, promotion, promotion_opt_in or campaign_join.
	Action string `json:"action"`
	// SubjectID is the campaign or promotion id ("" to create a new one).
	SubjectID string `json:"subject_id"`
	// Code is the one-time code (verify only).
	Code string `json:"code,omitempty"`
}

// ConsentToken is a verified consent.
type ConsentToken struct {
	ConsentOTPToken string    `json:"consent_otp_token"`
	Action          string    `json:"action"`
	SubjectID       string    `json:"subject_id"`
	ExpiresAt       time.Time `json:"expires_at"`
	// Header is where the token goes on the request it approves.
	Header string `json:"header"`
}

// consentPurpose binds a code to one action and subject, so a code asked for one thing cannot
// approve another.
func consentPurpose(action, subject string) string {
	return "partner_consent:" + action + ":" + subject
}

// consentOwner checks the caller is the owner of the current store and the request is well formed.
func consentOwner(p auth.Principal, in *ConsentIn) error {
	if err := perms.RequireOwner(p, "approve this"); err != nil {
		return err
	}
	if p.StoreID == "" {
		return httpx.Forbidden("Choose a store first.")
	}
	in.SubjectID = strings.TrimSpace(in.SubjectID)
	if !perms.ValidConsent(in.Action, in.SubjectID) {
		return httpx.Unprocessable("bad_consent", "Unknown action or subject.")
	}
	return nil
}

// sendConsentCode answers POST /v1/partner/consents/otp: a code to the owner's phone.
func (s *Service) sendConsentCode(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in ConsentIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := consentOwner(p, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Code != "" {
		httpx.WriteError(w, r, httpx.BadRequest("bad_request", "Send the code to /verify."))
		return
	}
	phone, err := s.ownerPhone(r.Context(), p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sent, err := s.OTP.SendWith(r.Context(), phone, consentPurpose(in.Action, in.SubjectID), s.ip(r), auth.SendOptions{Verified: true})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !sent.Delivered {
		httpx.WriteError(w, r, &httpx.Error{Status: 409, Code: "telegram_link_required",
			Message: "Open Telegram with the link and tap \"Share my number\". The owner's code will arrive there.",
			Details: map[string]any{"link": sent.Link}})
		return
	}
	via := sent.Channel
	if _, err := s.Pool.Exec(r.Context(), `INSERT INTO partner_consent_ledger (partner_id, store_id, owner_user_id, action, subject_id, event, ip)
		VALUES ($1, $2, $3, $4, $5, 'otp_sent', $6)`, p.PartnerID, p.StoreID, p.ID, in.Action, in.SubjectID, s.ip(r)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"sent": true, "via": via, "expires_in_s": int(s.OTP.ValidFor().Seconds())})
}

// verifyConsentCode answers POST /v1/partner/consents/verify: the code for a consent token.
func (s *Service) verifyConsentCode(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var in ConsentIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := consentOwner(p, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	phone, err := s.ownerPhone(r.Context(), p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.OTP.Verify(r.Context(), phone, consentPurpose(in.Action, in.SubjectID), in.Code); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := ConsentToken{ConsentOTPToken: hex.EncodeToString(raw), Action: in.Action, SubjectID: in.SubjectID,
		ExpiresAt: time.Now().Add(consentTokenTTL).UTC().Truncate(time.Second), Header: perms.ConsentHeader}
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var tokenID string
		if err := tx.QueryRow(r.Context(), `INSERT INTO partner_consent_tokens (token_hash, partner_id, store_id, owner_user_id, action, subject_id, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id::text`, perms.HashConsentToken(out.ConsentOTPToken), p.PartnerID, p.StoreID, p.ID,
			in.Action, in.SubjectID, out.ExpiresAt).Scan(&tokenID); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO partner_consent_ledger (partner_id, store_id, owner_user_id, action, subject_id, event, token_id, ip)
			VALUES ($1, $2, $3, $4, $5, 'granted', $6, $7)`, p.PartnerID, p.StoreID, p.ID, in.Action, in.SubjectID, tokenID, s.ip(r))
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// consentHistory answers GET /v1/partner/consents: the store's consent ledger, newest first.
func (s *Service) consentHistory(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := perms.RequireManage(p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT id, action, subject_id, event, created_at FROM partner_consent_ledger
		WHERE store_id::text = $1 ORDER BY id DESC LIMIT 200`, p.StoreID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type entry struct {
		ID        int64     `json:"id"`
		Action    string    `json:"action"`
		SubjectID string    `json:"subject_id"`
		Event     string    `json:"event"`
		At        time.Time `json:"at"`
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		return e, row.Scan(&e.ID, &e.Action, &e.SubjectID, &e.Event, &e.At)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"entries": list})
}
