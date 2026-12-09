package services

import (
	"slices"

	"hyperlocall/internal/settings"
)

// SignOff is an outside check (CA or Lawyer) a service needs before it may go live as a
// transactional service. The owner marks it cleared in the console once the adviser has signed off;
// until then the switchboard refuses Live (directory mode needs none: nothing is sold through us).
type SignOff struct {
	// Key names the item in the setting compliance.cleared_signoffs.
	Key string `json:"key"`
	// Who must sign it off: "CA" or "Lawyer".
	Who string `json:"who"`
	// Text says what must be checked, in plain words.
	Text string `json:"text"`
	// Services are the service keys that wait for it.
	Services []string `json:"services"`
}

// SignOffs are the open outside checks per service (docs/STATUS.md "Open (CA)" and "Open (Lawyer)").
// The always-live retail services and Parcel/Printing carry none here: their items are platform-wide
// and already handled by admin settings.
var SignOffs = []SignOff{
	{Key: "food_sec95_gst", Who: "CA", Text: "GST on restaurant food under section 9(5)", Services: []string{"food"}},
	{Key: "booking_sac", Who: "CA", Text: "SAC codes and GST for booked services", Services: []string{"grooming", "repairs", "pet_care", "community", "legal_docs"}},
	{Key: "scrap_self_invoice", Who: "CA", Text: "Self-invoice for scrap bought from customers", Services: []string{"scrap"}},
	{Key: "scrap_ewaste", Who: "Lawyer", Text: "E-waste rules for scrap pickups", Services: []string{"scrap"}},
	{Key: "health_dpdp", Who: "Lawyer", Text: "Health-data consent wording, retention and pharmacist rules (DPDP Act 2023 / Rules 2025)", Services: []string{"healthcare"}},
	{Key: "legal_docs_practice", Who: "Lawyer", Text: "Rules for listing legal and document professionals", Services: []string{"legal_docs"}},
	{Key: "garden_licences", Who: "Lawyer", Text: "Licences to sell seeds, fertiliser and pesticides", Services: []string{"garden_farm"}},
	{Key: "pet_care_licences", Who: "Lawyer", Text: "Licences for pet grooming, boarding and pet food", Services: []string{"pet_care"}},
	{Key: "transport_rules", Who: "Lawyer", Text: "Goods-vehicle and gig-worker rules for house shifting", Services: []string{"transport"}},
}

// SignOffSetting is the owner-only list of sign-offs already cleared.
const SignOffSetting = "compliance.cleared_signoffs"

// init registers the cleared sign-offs setting.
func init() {
	keys := make([]string, 0, len(SignOffs))
	for _, s := range SignOffs {
		keys = append(keys, s.Key)
	}
	settings.Register(settings.Def{Key: SignOffSetting, Group: "Compliance", Kind: settings.KindList, Options: keys, Default: "",
		OwnerOnly: true, Label: "Outside sign-offs cleared",
		Help: "Tick an item only after your CA or lawyer has signed it off. A service waiting for an item cannot be put live (directory mode is not affected). (CA)/(Lawyer)"})
}

// OpenSignOffs returns the sign-offs a service still waits for, given the cleared keys.
func OpenSignOffs(serviceKey string, cleared []string) []SignOff {
	out := []SignOff{}
	for _, s := range SignOffs {
		if slices.Contains(s.Services, serviceKey) && !slices.Contains(cleared, s.Key) {
			out = append(out, s)
		}
	}
	return out
}
