// Package extras holds the customer app's extras (P13): search suggestions, barcode lookup, product
// reviews, back-in-stock and price-drop alerts, live share links, a waitlist for areas not served
// yet, referrals, search gaps for the buying team, app-link files and small link-preview pages.
package extras

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/cache"
	"hyperlocall/internal/jobs"
	"hyperlocall/internal/media"
	"hyperlocall/internal/notify"
	"hyperlocall/internal/perms"
	"hyperlocall/internal/services"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tracking"
)

func init() {
	settings.Register(
		settings.Def{Key: "referrals.enabled", Group: "Rewards", Kind: settings.KindBool, Default: "false",
			Label: "Referrals on", Help: "Invite-a-friend rewards in the app. (Lawyer, CA: reward terms and tax on rewards)"},
		settings.Def{Key: "referrals.reward_coins_paise", Group: "Rewards", Kind: settings.KindNumber, Default: "5000", Unit: "paise", Min: 0, Max: 100000,
			Label: "Referral reward (coins)", Help: "Coins each person gets after the friend's first delivered order. (Lawyer, CA)"},
		settings.Def{Key: "apps.android_package", Group: "Apps", Kind: settings.KindText, Default: "",
			Label: "Android package name", Help: "For Android app links (assetlinks.json). Empty: the file answers 404."},
		settings.Def{Key: "apps.android_sha256", Group: "Apps", Kind: settings.KindText, Default: "",
			Label: "Android signing SHA-256", Help: "The release key's SHA-256 fingerprint, for app links."},
		settings.Def{Key: "apps.ios_app_id", Group: "Apps", Kind: settings.KindText, Default: "",
			Label: "iOS app id", Help: "TEAMID.bundle.id, for universal links (apple-app-site-association)."},
	)
}

// Job kinds.
const (
	JobAlerts    = "alerts.check"
	JobWaitlist  = "waitlist.notify"
	JobReferrals = "referrals.reward"
)

// Service serves the extras.
type Service struct {
	Pool     *pgxpool.Pool
	Tokens   *auth.Tokens
	Settings *settings.Store
	Catalog  *services.Catalog
	Cache    cache.Cache
	Notify   *notify.Engine
	Tracking tracking.Store
	// Media describes product pictures for link pages (nil: pages carry no image).
	Media *media.Service
	// Hash turns a device or user id into its stored form (merch.HashID).
	Hash func(id string) string
	// CallerID is the signed-in customer of a request ("" for a visitor).
	CallerID func(r *http.Request) string
	// Now is the clock (tests set it).
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Routes registers the extras' routes.
func (s *Service) Routes(mux *http.ServeMux) {
	customer := s.Tokens.Require([]string{auth.KindCustomer})
	mux.HandleFunc("GET /v1/search/suggest", s.suggest)
	mux.HandleFunc("GET /v1/barcodes/{code}", s.byCode)
	mux.HandleFunc("GET /v1/products/{id}/reviews", s.reviews)
	mux.Handle("GET /v1/me/alerts", customer(http.HandlerFunc(s.listAlerts)))
	mux.Handle("PUT /v1/me/alerts/{product_id}", customer(http.HandlerFunc(s.setAlert)))
	mux.Handle("DELETE /v1/me/alerts/{product_id}", customer(http.HandlerFunc(s.deleteAlert)))
	mux.Handle("POST /v1/share", customer(http.HandlerFunc(s.createShare)))
	mux.Handle("DELETE /v1/share/{token}", customer(http.HandlerFunc(s.revokeShare)))
	mux.HandleFunc("GET /v1/share/{token}", s.publicShare)
	mux.HandleFunc("GET /t/{token}", s.sharePage)
	mux.HandleFunc("POST /v1/waitlist", s.joinWaitlist)
	mux.Handle("GET /v1/me/referral", customer(http.HandlerFunc(s.myReferral)))
	mux.Handle("POST /v1/me/referral/claim", customer(http.HandlerFunc(s.claimReferral)))
	mux.HandleFunc("GET /.well-known/assetlinks.json", s.assetLinks)
	mux.HandleFunc("GET /.well-known/apple-app-site-association", s.appleAssociation)
	mux.HandleFunc("GET /p/{id}", s.productLink)
	mux.HandleFunc("GET /s/{id}", s.storeLink)
	mux.HandleFunc("GET /c/{slug}", s.campaignLink)

	read := perms.AdminRoute(s.Tokens, perms.AdminReadOnly)
	mux.Handle("GET /v1/admin/waitlist", read(http.HandlerFunc(s.adminWaitlist)))
	mux.Handle("GET /v1/admin/studio/search-gaps", read(http.HandlerFunc(s.searchGaps)))
}

// RegisterJobs registers the alert, waitlist and referral jobs.
func (s *Service) RegisterJobs(w *jobs.Worker) []jobs.Periodic {
	w.Handle(JobAlerts, func(ctx context.Context, _ json.RawMessage) error { _, err := s.CheckAlerts(ctx); return err })
	w.Handle(JobWaitlist, func(ctx context.Context, _ json.RawMessage) error { _, err := s.NotifyWaitlist(ctx); return err })
	w.Handle(JobReferrals, func(ctx context.Context, _ json.RawMessage) error { _, err := s.RewardReferrals(ctx); return err })
	return []jobs.Periodic{{Kind: JobAlerts, Every: 15 * time.Minute}, {Kind: JobWaitlist, Every: time.Hour}, {Kind: JobReferrals, Every: 6 * time.Hour}}
}

// Geohash6 is the ~1 km cell of a point (base32 geohash, 6 characters). The waitlist keeps only it.
func Geohash6(lat, lng float64) string {
	const base32 = "0123456789bcdefghjkmnpqrstuvwxyz"
	latLo, latHi, lngLo, lngHi := -90.0, 90.0, -180.0, 180.0
	var out strings.Builder
	bit, ch, even := 0, 0, true
	for out.Len() < 6 {
		if even {
			mid := (lngLo + lngHi) / 2
			if lng >= mid {
				ch, lngLo = ch<<1|1, mid
			} else {
				ch, lngHi = ch<<1, mid
			}
		} else {
			mid := (latLo + latHi) / 2
			if lat >= mid {
				ch, latLo = ch<<1|1, mid
			} else {
				ch, latHi = ch<<1, mid
			}
		}
		even = !even
		if bit++; bit == 5 {
			out.WriteByte(base32[ch])
			bit, ch = 0, 0
		}
	}
	return out.String()
}

// geohashCenter is the middle of a geohash cell.
func geohashCenter(h string) (lat, lng float64) {
	const base32 = "0123456789bcdefghjkmnpqrstuvwxyz"
	latLo, latHi, lngLo, lngHi := -90.0, 90.0, -180.0, 180.0
	even := true
	for _, c := range h {
		v := strings.IndexRune(base32, c)
		for b := 4; b >= 0; b-- {
			on := v>>b&1 == 1
			if even {
				mid := (lngLo + lngHi) / 2
				if on {
					lngLo = mid
				} else {
					lngHi = mid
				}
			} else {
				mid := (latLo + latHi) / 2
				if on {
					latLo = mid
				} else {
					latHi = mid
				}
			}
			even = !even
		}
	}
	return (latLo + latHi) / 2, (lngLo + lngHi) / 2
}
