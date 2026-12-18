// Package perms is the single place that answers "may this person do this?", for the people at a
// store and for the people in the admin console.
//
// At a store (the Partner app):
//   - the owner may do everything, including every money decision;
//   - a manager runs the shop (products, prices, offers, ads, the store page, hours, staff), but never
//     makes money decisions; the admin can switch any of a manager's powers off per store and cap
//     the size of a manager's offers;
//   - staff serve customers at the counter (POS) and pack; packers only pack and count stock;
//   - a professional (salon at home, electrician ...) runs their own jobs.
//
// Money decisions are not switches: they belong to the owner alone, and no setting can hand them to
// anyone else.
//
// In the console, each admin action lists the roles that may do it; the owner may do everything.
package perms

import (
	"context"
	"encoding/json"
	"slices"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// The roles of people who work for a partner.
const (
	RoleOwner        = "owner"
	RoleManager      = "manager"
	RoleStaff        = "staff"
	RolePacker       = "packer"
	RoleProfessional = "professional"
)

// StoreRoles lists every store role.
var StoreRoles = []string{RoleOwner, RoleManager, RoleStaff, RolePacker, RoleProfessional}

// The powers the admin can switch per store. All are ON for managers until the admin turns one off.
const (
	EditProducts    = "edit_products"     // add products and change listings
	EditPrices      = "edit_prices"       // change prices and MRP
	RunOffers       = "run_offers"        // run store offers (discounts)
	MaxOfferBP      = "max_offer_bp"      // largest offer a manager may run, in basis points
	ListOpenBox     = "list_open_box"     // list open-box and graded items
	AcceptHighValue = "accept_high_value" // accept orders that contain high-value goods (5.17)
	StartStopStore  = "start_stop_store"  // open and close the store for orders, busy mode
	RunAds          = "run_ads"           // design ads and send them for approval
	DesignStore     = "design_store"      // edit the store's Studio pages (MERCHANT_STORE, and MERCHANT_FLAGSHIP when turned on) and submit them
	ManageStaff     = "manage_staff"      // add and remove staff and packers
	EditHours       = "edit_hours"        // opening hours, holidays, capacity
)

// Kinds lists every switch and its kind of value: "bool" or "bp".
var Kinds = map[string]string{
	EditProducts: "bool", EditPrices: "bool", RunOffers: "bool", MaxOfferBP: "bp", ListOpenBox: "bool",
	AcceptHighValue: "bool", StartStopStore: "bool", RunAds: "bool", DesignStore: "bool", ManageStaff: "bool", EditHours: "bool",
}

// Phrases says each switch in plain words, finishing "... permission to <phrase>".
var Phrases = map[string]string{
	EditProducts: "add and change products", EditPrices: "change prices", RunOffers: "run offers",
	MaxOfferBP: "run bigger offers", ListOpenBox: "list open-box and graded items", AcceptHighValue: "accept high-value orders",
	StartStopStore: "open or close the store", RunAds: "design and send ads", DesignStore: "change the store page",
	ManageStaff: "add and remove staff", EditHours: "change opening hours",
}

// managerOffByDefault lists switches that start OFF for managers (the admin must allow them).
var managerOffByDefault = map[string]bool{AcceptHighValue: true}

// Offer limits in basis points (100 bp = 1%).
const (
	// DefaultMaxOfferBP is the largest offer a manager may run until the admin says otherwise (25%).
	DefaultMaxOfferBP = 2500
	// HardMaxOfferBP is the largest offer anyone at a store may ever run, owners included (50%).
	HardMaxOfferBP = 5000
)

// Validate checks the admin's switches: only known keys, and the right kind of value.
func Validate(raw map[string]any) error {
	for key, value := range raw {
		kind, known := Kinds[key]
		if !known {
			return httpx.BadRequest("unknown_permission", "Unknown store permission: "+key+".")
		}
		switch kind {
		case "bool":
			if _, ok := value.(bool); !ok {
				return httpx.BadRequest("bad_permission", key+" must be on or off.")
			}
		case "bp":
			n, ok := value.(float64)
			if !ok || n != float64(int(n)) || n < 0 || n > HardMaxOfferBP {
				return httpx.BadRequest("bad_permission", key+" must be a whole number from 0 to 5000 (basis points).")
			}
		}
	}
	return nil
}

// Effective returns what a manager can really do at a store: the admin's saved switches over the
// defaults. The result has every known switch.
func Effective(stored map[string]any) map[string]any {
	out := make(map[string]any, len(Kinds))
	for key, kind := range Kinds {
		if kind == "bp" {
			out[key] = DefaultMaxOfferBP
		} else {
			out[key] = !managerOffByDefault[key]
		}
	}
	for key, value := range stored {
		kind, known := Kinds[key]
		if !known {
			continue
		}
		switch v := value.(type) {
		case bool:
			if kind == "bool" {
				out[key] = v
			}
		case float64:
			if kind == "bp" && v >= 0 && v <= HardMaxOfferBP && v == float64(int(v)) {
				out[key] = int(v)
			}
		}
	}
	return out
}

// storeSwitches reads the admin's saved switches for a store (empty when damaged or missing).
func storeSwitches(ctx context.Context, q db.Querier, storeID string) (map[string]any, error) {
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT permissions FROM stores WHERE id::text = $1`, storeID).Scan(&raw); err != nil {
		return nil, err
	}
	saved := map[string]any{}
	if json.Unmarshal(raw, &saved) != nil {
		return map[string]any{}, nil
	}
	return saved, nil
}

// StoreEffective returns a store's real manager switches.
func StoreEffective(ctx context.Context, q db.Querier, storeID string) (map[string]any, error) {
	saved, err := storeSwitches(ctx, q, storeID)
	if err != nil {
		return nil, err
	}
	return Effective(saved), nil
}

// Allowed reports whether a signed-in partner may use a switch at their current store. The owner
// always may; a manager may unless the admin switched it off; nobody else may.
func Allowed(ctx context.Context, q db.Querier, p auth.Principal, key string) (bool, error) {
	if Kinds[key] != "bool" || p.Kind != auth.KindPartner || p.StoreID == "" {
		return false, nil
	}
	switch p.Role {
	case RoleOwner:
		return true, nil
	case RoleManager:
		eff, err := StoreEffective(ctx, q, p.StoreID)
		if err != nil {
			return false, err
		}
		on, _ := eff[key].(bool)
		return on, nil
	}
	return false, nil
}

// Require is Allowed as an error: a plain "forbidden" answer, or nil when allowed.
func Require(ctx context.Context, q db.Querier, p auth.Principal, key string) error {
	ok, err := Allowed(ctx, q, p, key)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	if p.Role == RoleManager {
		return httpx.Forbidden("HyperLocall has switched off your permission to " + Phrases[key] + ". Ask HyperLocall support.")
	}
	return httpx.Forbidden("Only the owner or a manager can " + Phrases[key] + ".")
}

// OfferLimitBP is the largest offer this person may run, in basis points: the owner up to 50%, a
// manager up to the admin's limit for the store, anyone else none.
func OfferLimitBP(ctx context.Context, q db.Querier, p auth.Principal) (int, error) {
	switch p.Role {
	case RoleOwner:
		return HardMaxOfferBP, nil
	case RoleManager:
		eff, err := StoreEffective(ctx, q, p.StoreID)
		if err != nil {
			return 0, err
		}
		n, _ := eff[MaxOfferBP].(int)
		return n, nil
	}
	return 0, nil
}

// RequireOwner is the rule for money decisions: only the owner of the business may make them.
// what finishes the sentence "Only the owner can ...". No switch can change this.
func RequireOwner(p auth.Principal, what string) error {
	if p.Kind != auth.KindPartner || p.Role != RoleOwner || p.PartnerID == "" {
		return httpx.Forbidden("Only the owner can " + what + ".")
	}
	return nil
}

// RequireManage is the rule for day-to-day running: the owner or a manager (never staff or packers).
func RequireManage(p auth.Principal) error {
	if p.Kind != auth.KindPartner || p.StoreID == "" || (p.Role != RoleOwner && p.Role != RoleManager) {
		return httpx.Forbidden("Only the owner or a manager can do this.")
	}
	return nil
}

// RequireStoreRole allows only the listed store roles at the current store.
func RequireStoreRole(p auth.Principal, roles ...string) error {
	if p.Kind != auth.KindPartner || p.StoreID == "" || !slices.Contains(roles, p.Role) {
		return httpx.Forbidden("Your role at this store does not allow this.")
	}
	return nil
}

// ---------------------------------------------------------------- admin console

// Admin actions. Each lists the admin roles allowed; the owner may always.
const (
	AdminPartnersReview = "partners.review" // approve or reject partners, stores and licences
	AdminKYCView        = "kyc.view"        // open KYC and licence documents
	AdminPilotsReview   = "pilots.review"   // approve pilots and their documents
	AdminPilotTier      = "pilots.tier"     // grant or remove the pro tier
	AdminPilotPay       = "pilots.pay"      // set one pilot's own pay terms
	AdminStoreSwitches  = "stores.switches" // change a store's manager powers
	AdminStoreTerms     = "stores.terms"    // set one store's own commission and customer charges
	AdminPlacesEdit     = "places.edit"     // cities, zones, shift slots
	AdminServicesEdit   = "services.edit"   // services, categories, the switchboard
	AdminCatalogEdit    = "catalog.edit"    // master products, specs, images
	AdminMoneyView      = "money.view"      // payments, settlements, reports
	AdminSupportAct     = "support.act"     // tickets, refunds within limits
	AdminLookEdit       = "look.edit"       // Studio docs (draft, edit, submit), palettes, templates
	AdminStudioPublish  = "studio.publish"  // approve, publish and roll back Studio pages
	AdminPromoEdit      = "promo.edit"      // coupons, store-offer review, festivals
	AdminReadOnly       = "console.read"    // read-only pages
	AdminDispatchAct    = "dispatch.act"    // assign a pilot by hand, answer SOS alerts
	AdminPilotSafety    = "pilots.safety"   // clear a pilot's location warnings
)

// adminMatrix maps each action to the roles that may do it (besides the owner).
var adminMatrix = map[string][]string{
	AdminPartnersReview: {auth.RoleOps},
	AdminKYCView:        {auth.RoleOps},
	AdminPilotsReview:   {auth.RoleOps},
	AdminPilotTier:      {auth.RoleOps},
	AdminPilotPay:       {auth.RoleFinance},
	AdminStoreSwitches:  {auth.RoleOps},
	AdminStoreTerms:     {auth.RoleFinance},
	AdminPlacesEdit:     {auth.RoleOps},
	AdminServicesEdit:   {auth.RoleOps},
	AdminCatalogEdit:    {auth.RoleOps, auth.RoleCatalog},
	AdminMoneyView:      {auth.RoleFinance},
	AdminSupportAct:     {auth.RoleOps, auth.RoleSupport},
	AdminLookEdit:       {auth.RoleMarketing},
	AdminStudioPublish:  {auth.RoleMarketing},
	AdminPromoEdit:      {auth.RoleMarketing},
	AdminReadOnly:       {auth.RoleOps, auth.RoleFinance, auth.RoleSupport, auth.RoleCatalog, auth.RoleMarketing, auth.RoleViewer},
	AdminDispatchAct:    {auth.RoleOps, auth.RoleSupport},
	AdminPilotSafety:    {auth.RoleOps},
}

// AdminRolesFor returns the admin roles (besides the owner) allowed to do an action. An unknown
// action allows nobody but the owner.
func AdminRolesFor(action string) []string {
	roles, ok := adminMatrix[action]
	if !ok {
		return []string{auth.RoleOwner}
	}
	return roles
}

// AdminCan reports whether an admin role may do an action.
func AdminCan(role, action string) bool {
	return role == auth.RoleOwner || slices.Contains(adminMatrix[action], role)
}

// AdminRoute returns route middleware that lets through only admins whose role may do action.
func AdminRoute(t *auth.Tokens, action string) httpx.Middleware {
	return t.Require([]string{auth.KindAdmin}, AdminRolesFor(action)...)
}
