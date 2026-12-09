package partners

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"hyperlocall/internal/db"
	"hyperlocall/internal/settings"
)

// init registers the KYC settings.
func init() {
	settings.Register(
		settings.Def{Key: "kyc.penny_drop_provider", Group: "Partner KYC", Kind: settings.KindChoice, Default: "fake",
			Options: []string{"fake", "manual"}, NotInProduction: []string{"fake"},
			Label: "Bank account check", Help: "manual: finance checks a cancelled cheque or bank letter and marks the account verified. fake approves every account and is for testing only. A bank's penny-drop API can be added when the owner chooses one."},
		settings.Def{Key: "kyc.licence_reminder_days", Group: "Partner KYC", Kind: settings.KindNumber, Unit: "days", Default: "30", Min: 1, Max: 180,
			Label: "Remind about a licence expiring within", Help: "The partner and the console are told this many days before a licence runs out."},
	)
}

// panPattern is the shape of an Indian PAN: 5 letters, 4 digits, 1 letter.
var panPattern = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)

// ifscPattern is the shape of an IFSC code: 4 letters, a zero, 6 letters or digits.
var ifscPattern = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)

// accountPattern is the shape of an Indian bank account number: 9 to 18 digits.
var accountPattern = regexp.MustCompile(`^[0-9]{9,18}$`)

// gstinPattern is the shape of a GSTIN (the check digit is verified separately).
var gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

// CleanPAN upper-cases a PAN and checks its shape.
func CleanPAN(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	return s, panPattern.MatchString(s)
}

// CleanIFSC upper-cases an IFSC code and checks its shape.
func CleanIFSC(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	return s, ifscPattern.MatchString(s)
}

// CleanAccount removes spaces from an account number and checks its shape.
func CleanAccount(s string) (string, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	return s, accountPattern.MatchString(s)
}

// gstinChars is the alphabet of the GSTIN check-digit calculation.
const gstinChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// ValidGSTIN checks a GSTIN's shape, its state code (01–38) and its check digit.
func ValidGSTIN(s string) bool {
	if !gstinPattern.MatchString(s) || s[:2] < "01" || s[:2] > "38" {
		return false
	}
	sum := 0
	for i := 0; i < 14; i++ {
		v := strings.IndexByte(gstinChars, s[i])
		factor := 1
		if i%2 == 1 {
			factor = 2
		}
		p := v * factor
		sum += p/36 + p%36
	}
	check := (36 - sum%36) % 36
	return s[14] == gstinChars[check]
}

// PANHint shows the first three and last two characters of a PAN: "ABCxxxx4F".
func PANHint(pan string) string {
	if len(pan) != 10 {
		return ""
	}
	return pan[:3] + "xxxx" + pan[8:]
}

// AccountHint shows the last four digits of an account number.
func AccountHint(acc string) string {
	if len(acc) < 4 {
		return ""
	}
	return "xxxx" + acc[len(acc)-4:]
}

// PennyDropResult is what a bank-account check found.
type PennyDropResult struct {
	// Status is verified, failed or manual_review.
	Status string
	// NameAtBank is the account holder's name as the bank has it (empty for manual review).
	NameAtBank string
	// Ref is the provider's reference for the check.
	Ref string
}

// PennyDrop checks that a bank account exists and belongs to the partner. The account number and
// IFSC are sent to the provider because checking them is its job.
type PennyDrop interface {
	Check(ctx context.Context, account, ifsc, holder string) (PennyDropResult, error)
}

// FakePennyDrop approves every account (tests and staging only; production refuses it).
type FakePennyDrop struct{}

// Check implements PennyDrop.
func (FakePennyDrop) Check(_ context.Context, _, _, holder string) (PennyDropResult, error) {
	return PennyDropResult{Status: "verified", NameAtBank: strings.ToUpper(holder), Ref: "fake"}, nil
}

// ManualPennyDrop leaves the account for finance to verify from a cancelled cheque or bank letter.
type ManualPennyDrop struct{}

// Check implements PennyDrop.
func (ManualPennyDrop) Check(context.Context, string, string, string) (PennyDropResult, error) {
	return PennyDropResult{Status: "manual_review"}, nil
}

// pennyDropFor returns the provider chosen in the console.
func pennyDropFor(s *settings.Store) (PennyDrop, error) {
	switch s.Text("kyc.penny_drop_provider") {
	case "manual":
		return ManualPennyDrop{}, nil
	case "fake":
		if s.IsProduction() {
			return nil, errors.New("the fake bank-account check is not allowed in production")
		}
		return FakePennyDrop{}, nil
	}
	return nil, errors.New("unknown bank-account check provider")
}

// Requirement is one licence a business type needs (MASTER_PROMPT 4.2, "Licence gate").
type Requirement struct {
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Note     string `json:"note,omitempty"`
}

// Requirements returns the licences a business type (a service key) needs, from the service's
// set-up in the console, and whether partners of that type are service professionals (services
// sold as bookings). ok is false for an unknown type, a service switched off, or one partners cannot
// join (parcel, transport).
func Requirements(ctx context.Context, q db.Querier, businessType string) (reqs []Requirement, professional, ok bool, err error) {
	var raw []byte
	var soldAs, status string
	err = q.QueryRow(ctx, `SELECT licence_requirements, sold_as, status FROM services WHERE key = $1`, businessType).Scan(&raw, &soldAs, &status)
	if db.IsNoRows(err) {
		return nil, false, false, nil
	}
	if err != nil {
		return nil, false, false, err
	}
	// Parcels and transport are done by pilots, not by partners. Scrap pickups are
	// the exception: a scrap dealer is a business that buys by weight with its own team and scale.
	// A service switched off does not exist for partners: it cannot be joined (off = invisible).
	if status == "off" {
		return nil, false, false, nil
	}
	if soldAs == "logistics" && businessType != "scrap" {
		return nil, false, false, nil
	}
	reqs = []Requirement{}
	if err := json.Unmarshal(raw, &reqs); err != nil {
		return nil, false, false, err
	}
	return reqs, soldAs == "booking", true, nil
}
