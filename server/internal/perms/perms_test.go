package perms

import (
	"testing"

	"hyperlocall/internal/auth"
)

// TestEffectiveDefaultsAndOverrides covers the defaults and the admin's switches.
func TestEffectiveDefaultsAndOverrides(t *testing.T) {
	eff := Effective(nil)
	if eff[EditPrices] != true || eff[MaxOfferBP] != DefaultMaxOfferBP {
		t.Fatalf("defaults = %v", eff)
	}
	if eff[AcceptHighValue] != false {
		t.Fatal("managers must not accept high-value orders until the admin allows it")
	}
	eff = Effective(map[string]any{EditPrices: false, MaxOfferBP: float64(1000), AcceptHighValue: true, "nonsense": true, RunAds: "yes"})
	if eff[EditPrices] != false || eff[MaxOfferBP] != 1000 || eff[AcceptHighValue] != true || eff[RunAds] != true {
		t.Fatalf("overrides = %v", eff)
	}
	if _, ok := eff["nonsense"]; ok {
		t.Fatal("unknown switch kept")
	}
	if Effective(map[string]any{MaxOfferBP: float64(9000)})[MaxOfferBP] != DefaultMaxOfferBP {
		t.Fatal("an offer cap above the hard limit was accepted")
	}
}

// TestValidate covers the admin's input checks.
func TestValidate(t *testing.T) {
	if Validate(map[string]any{EditPrices: true, MaxOfferBP: float64(2000)}) != nil {
		t.Fatal("valid switches refused")
	}
	for _, bad := range []map[string]any{{"x": true}, {EditPrices: "on"}, {MaxOfferBP: float64(6000)}, {MaxOfferBP: 1.5}} {
		if Validate(bad) == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

// TestMoneyIsOwnerOnly covers the rule that no role but the owner makes money decisions.
func TestMoneyIsOwnerOnly(t *testing.T) {
	for _, role := range StoreRoles {
		p := auth.Principal{Kind: auth.KindPartner, ID: "u", PartnerID: "p", StoreID: "s", Role: role}
		err := RequireOwner(p, "change the UPI ID")
		if (role == RoleOwner) != (err == nil) {
			t.Fatalf("role %s: RequireOwner = %v", role, err)
		}
	}
	if RequireOwner(auth.Principal{Kind: auth.KindCustomer, Role: RoleOwner}, "x") == nil {
		t.Fatal("a customer token passed the owner check")
	}
	for _, role := range []string{RoleStaff, RolePacker, RoleProfessional} {
		if RequireManage(auth.Principal{Kind: auth.KindPartner, StoreID: "s", Role: role}) == nil {
			t.Fatalf("%s passed RequireManage", role)
		}
	}
}

// TestAdminMatrix covers the console roles.
func TestAdminMatrix(t *testing.T) {
	if !AdminCan(auth.RoleOwner, "anything.at.all") {
		t.Fatal("the owner must be able to do everything")
	}
	if AdminCan(auth.RoleViewer, AdminPartnersReview) || AdminCan(auth.RoleSupport, AdminKYCView) || AdminCan(auth.RoleMarketing, AdminMoneyView) {
		t.Fatal("a role reached an action it should not")
	}
	if !AdminCan(auth.RoleCatalog, AdminCatalogEdit) || !AdminCan(auth.RoleFinance, AdminMoneyView) {
		t.Fatal("a role lost an action it needs")
	}
	if roles := AdminRolesFor("unknown.action"); len(roles) != 1 || roles[0] != auth.RoleOwner {
		t.Fatalf("unknown action roles = %v", roles)
	}
}
