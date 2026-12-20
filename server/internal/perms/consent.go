package perms

// Owner consent: money a store commits to (an ad campaign, a merchant-funded offer, joining a
// platform promotion or campaign) needs the store owner's approval by a one-time code. The owner
// asks for a code (POST /v1/partner/consents/otp), types it (POST /v1/partner/consents/verify) and
// gets a short-lived token bound to this store, this action and this subject. The request that
// commits the money carries the token in the X-Consent-Token header; it is used up in the same
// transaction, and every step is a row in the append-only partner_consent_ledger.

import (
	"context"
	"crypto/sha256"
	"regexp"
	"slices"
	"strings"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// Consent actions.
const (
	ConsentAdsCampaign    = "ads_campaign"     // subject: "" to create one, the campaign id to send or resume it
	ConsentPromotion      = "promotion"        // subject: "" to create one, the promotion id to edit it
	ConsentPromotionOptIn = "promotion_opt_in" // subject: the platform promotion id
	ConsentCampaignJoin   = "campaign_join"    // subject: the campaign id
	ConsentCouponOptIn    = "coupon_opt_in"    // subject: the coupon id
	ConsentFreeDelivery   = "free_delivery"    // subject: "" (turning on or changing the shop's free delivery)
)

// ConsentActions are every action that needs the owner's consent.
var ConsentActions = []string{ConsentAdsCampaign, ConsentPromotion, ConsentPromotionOptIn, ConsentCampaignJoin, ConsentCouponOptIn, ConsentFreeDelivery}

// ConsentHeader carries the consent_otp_token on the request that commits the money.
const ConsentHeader = "X-Consent-Token"

var consentTokenRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// consentSubjectRe is an id (uuid or number) or empty.
var consentSubjectRe = regexp.MustCompile(`^[0-9a-zA-Z-]{0,64}$`)

// ValidConsent reports whether action and subject are well formed.
func ValidConsent(action, subject string) bool {
	return slices.Contains(ConsentActions, action) && consentSubjectRe.MatchString(subject)
}

// HashConsentToken is how a consent token is stored.
func HashConsentToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// errConsentRequired is the single answer for a missing, wrong, used or expired token.
var errConsentRequired = &httpx.Error{Status: 403, Code: "consent_required",
	Message: "The store owner must approve this with a one-time code first."}

// RequireOwnerConsent uses up the owner's consent token for this store, action and subject inside
// the caller's transaction (so a failed request leaves the token unused), and records the use.
func RequireOwnerConsent(ctx context.Context, q db.Querier, p auth.Principal, action, subject, token string) error {
	if p.Kind != auth.KindPartner || p.StoreID == "" || !ValidConsent(action, subject) {
		return errConsentRequired
	}
	token = strings.TrimSpace(token)
	if !consentTokenRe.MatchString(token) {
		return errConsentRequired
	}
	var tokenID, partnerID, ownerID string
	err := q.QueryRow(ctx, `UPDATE partner_consent_tokens SET used_at = now(), used_by = $5
		WHERE token_hash = $1 AND store_id::text = $2 AND action = $3 AND subject_id = $4 AND used_at IS NULL AND expires_at > now()
		RETURNING id::text, partner_id::text, owner_user_id::text`, HashConsentToken(token), p.StoreID, action, subject, p.ID).
		Scan(&tokenID, &partnerID, &ownerID)
	if db.IsNoRows(err) {
		return errConsentRequired
	}
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO partner_consent_ledger (partner_id, store_id, owner_user_id, action, subject_id, event, token_id, used_by)
		VALUES ($1, $2, $3, $4, $5, 'used', $6, $7)`, partnerID, p.StoreID, ownerID, action, subject, tokenID, p.ID)
	return err
}
