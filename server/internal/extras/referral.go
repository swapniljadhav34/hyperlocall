package extras

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/coins"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/notify"
)

// Referral windows: a claim within 7 days of sign-up; the reward 7 days after the first delivered
// order, so a cancel or refund in that time refuses it.
const (
	claimWindow  = 7 * 24 * time.Hour
	rewardWait   = 7 * 24 * time.Hour
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O or 1/I, so codes read aloud cleanly
)

// claimFacts are what a referral claim is judged on.
type claimFacts struct {
	Enabled        bool
	SelfCode       bool // the code is the claimer's own
	SignedUp       time.Time
	HasOrder       bool // the claimer has ordered before
	DeviceUsed     bool // this device already made a claim
	InviterDevice  bool // this device belongs to the inviter
	AlreadyClaimed bool
}

// claimRefusal says why a claim is refused ("" when it is accepted), in plain words.
func claimRefusal(now time.Time, f claimFacts) string {
	switch {
	case !f.Enabled:
		return "Invites are not open right now."
	case f.SelfCode:
		return "This is your own code."
	case f.AlreadyClaimed:
		return "You have already used an invite code."
	case now.Sub(f.SignedUp) > claimWindow:
		return "Invite codes work only in the first 7 days after you sign up."
	case f.HasOrder:
		return "Invite codes work only before your first order."
	case f.DeviceUsed || f.InviterDevice:
		return "An invite code was already used on this phone."
	}
	return ""
}

// newCode makes an 8-character referral code.
func newCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b), nil
}

// myReferral answers GET /v1/me/referral: the caller's code (made on first ask) and counts.
func (s *Service) myReferral(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.Settings.Bool("referrals.enabled") {
		httpx.WriteError(w, r, httpx.NotFound("Invites are not open right now."))
		return
	}
	userID := auth.MustPrincipal(r).ID
	code, err := s.codeOf(ctx, userID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var joined, rewarded int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status = 'rewarded') FROM referrals WHERE inviter_id::text = $1`, userID).
		Scan(&joined, &rewarded); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"code": code, "reward_coins_paise": s.Settings.Int("referrals.reward_coins_paise"),
		"joined": joined, "rewarded": rewarded})
}

// codeOf returns the user's referral code, making one the first time.
func (s *Service) codeOf(ctx context.Context, userID string) (string, error) {
	for range 5 {
		var code string
		err := s.Pool.QueryRow(ctx, `SELECT code FROM referral_codes WHERE user_id::text = $1`, userID).Scan(&code)
		if err == nil {
			return code, nil
		}
		if !db.IsNoRows(err) {
			return "", err
		}
		if code, err = newCode(); err != nil {
			return "", err
		}
		// A clash on the code retries with a new one; a clash on the user reads the winner.
		if _, err := s.Pool.Exec(ctx, `INSERT INTO referral_codes (user_id, code) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, code); err != nil {
			return "", err
		}
	}
	return "", httpx.Conflict("busy", "Please try again.")
}

// claimReferral answers POST /v1/me/referral/claim {code, device}.
func (s *Service) claimReferral(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code   string `json:"code"`
		Device string `json:"device"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ctx := r.Context()
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	if req.Device == "" || len(req.Device) > 200 || len(req.Code) < 6 || len(req.Code) > 10 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_code", "Enter the invite code."))
		return
	}
	userID := auth.MustPrincipal(r).ID
	_, device := waitlistRow(0, 0, req.Device, s.Hash)
	f := claimFacts{Enabled: s.Settings.Bool("referrals.enabled")}
	var inviter string
	err := s.Pool.QueryRow(ctx, `SELECT user_id::text FROM referral_codes WHERE code = $1`, req.Code).Scan(&inviter)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.Unprocessable("unknown_code", "This invite code doesn't exist."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	inviterHash := ""
	if s.Hash != nil {
		inviterHash = s.Hash(inviter)
	}
	f.SelfCode = inviter == userID
	if err := s.Pool.QueryRow(ctx, `SELECT u.created_at,
			EXISTS (SELECT 1 FROM orders WHERE user_id = u.id AND status <> 'payment_pending'),
			EXISTS (SELECT 1 FROM referrals WHERE device_hash = $2),
			EXISTS (SELECT 1 FROM referrals WHERE invitee_id = u.id),
			EXISTS (SELECT 1 FROM signal_events WHERE device_hash = $2 AND user_hash = $3 AND $3 <> '')
				OR EXISTS (SELECT 1 FROM referrals WHERE invitee_id::text = $4 AND device_hash = $2)
		FROM users u WHERE u.id::text = $1`, userID, device, inviterHash, inviter).
		Scan(&f.SignedUp, &f.HasOrder, &f.DeviceUsed, &f.AlreadyClaimed, &f.InviterDevice); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if why := claimRefusal(s.now(), f); why != "" {
		httpx.WriteError(w, r, httpx.Unprocessable("referral_refused", why))
		return
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO referrals (invitee_id, inviter_id, device_hash) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		userID, inviter, device); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "pending",
		"text": "Done. You both get coins after your first order is delivered."})
}

// rewardDecision says whether a pending referral is rewarded, refused (with the reason) or still waits.
func rewardDecision(now time.Time, deliveredAt *time.Time, cancelledOrRefunded bool) (status, reason string) {
	if deliveredAt == nil {
		return "pending", ""
	}
	if cancelledOrRefunded {
		return "refused", "first order cancelled or refunded"
	}
	if now.Sub(*deliveredAt) < rewardWait {
		return "pending", ""
	}
	return "rewarded", ""
}

// RewardReferrals grants coins to both people of each referral whose invitee's first delivered order
// passed its 7 days without a cancel or refund. The coins are a platform grant, never a transfer.
func (s *Service) RewardReferrals(ctx context.Context) (int, error) {
	if !s.Settings.Bool("referrals.enabled") {
		return 0, nil
	}
	amount := s.Settings.Int("referrals.reward_coins_paise")
	rows, err := s.Pool.Query(ctx, `SELECT r.invitee_id::text, r.inviter_id::text, o.id::text, o.delivered_at,
			o.status IN ('cancelled','returned_to_store','returned_to_sender')
				OR EXISTS (SELECT 1 FROM store_refunds sr WHERE sr.order_id = o.id)
				OR EXISTS (SELECT 1 FROM card_refunds cr WHERE cr.order_id = o.id)
		FROM referrals r
		LEFT JOIN LATERAL (SELECT id, delivered_at, status FROM orders WHERE user_id = r.invitee_id AND delivered_at IS NOT NULL
			ORDER BY delivered_at LIMIT 1) o ON true
		WHERE r.status = 'pending' LIMIT 500`)
	if err != nil {
		return 0, err
	}
	type due struct {
		invitee, inviter string
		order            *string
		delivered        *time.Time
		bad              *bool
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
		var d due
		return d, row.Scan(&d.invitee, &d.inviter, &d.order, &d.delivered, &d.bad)
	})
	if err != nil {
		return 0, err
	}
	done := 0
	now := s.now()
	for _, d := range list {
		status, reason := rewardDecision(now, d.delivered, d.bad != nil && *d.bad)
		switch status {
		case "refused":
			if _, err := s.Pool.Exec(ctx, `UPDATE referrals SET status = 'refused', reason = $2 WHERE invitee_id::text = $1 AND status = 'pending'`, d.invitee, reason); err != nil {
				return done, err
			}
		case "rewarded":
			err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE referrals SET status = 'rewarded', rewarded_at = now() WHERE invitee_id::text = $1 AND status = 'pending'`, d.invitee)
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				if amount <= 0 {
					return nil
				}
				for _, u := range []string{d.invitee, d.inviter} {
					if err := coins.Earn(ctx, tx, s.Settings, u, "referral:"+d.invitee+":"+u, amount, now); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return done, err
			}
			if s.Notify != nil && amount > 0 {
				for _, u := range []string{d.invitee, d.inviter} {
					_ = s.Notify.Send(ctx, s.Pool, u, "customer", notify.Note{Kind: "referral.reward", Title: "Coins added",
						Body: "Your invite reward of " + rupees(amount) + " in coins is in your wallet.", Data: map[string]string{"screen": "wallet"}, Collapse: "referral"})
				}
			}
			done++
		}
	}
	return done, nil
}
