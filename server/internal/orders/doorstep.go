package orders

// Delivery preference. Every order is handed over with the customer's 4-digit code (HAND_TO_ME).
// A customer may instead ask for the order to be left at the door (LEAVE_AT_DOOR), but only when
// losing it would be cheap and nothing is owed at the door: already paid online, worth less than
// delivery.otp_required_above_paise, no high-value goods, no prescription medicines, and delivered
// by a pilot. The pilot then needs a proof-of-delivery photo instead of the code.

import (
	"context"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/pricing"
	"hyperlocall/internal/settings"
)

// Delivery preferences.
const (
	HandToMe    = "HAND_TO_ME"
	LeaveAtDoor = "LEAVE_AT_DOOR"
)

// DoorFacts are what decides whether an order may be left at the door.
type DoorFacts struct {
	TotalPaise    int64
	PaymentMethod string
	ProOnly       bool
	HighValue     bool
	Prescription  bool
	Pickup        bool
}

// LeaveAtDoorAllowed reports why an order may not be left at the door ("" = it may).
func LeaveAtDoorAllowed(f DoorFacts, codeAbovePaise int64) string {
	switch {
	case f.Pickup:
		return "Store pickup orders are collected at the counter."
	case f.PaymentMethod != pricing.PayRazorpay && f.PaymentMethod != pricing.PayUPIStore:
		return "Only orders paid online can be left at the door."
	case f.TotalPaise >= codeAbovePaise:
		return "Orders of this value are handed over with your delivery code."
	case f.ProOnly || f.HighValue:
		return "High-value goods are handed over with your delivery code."
	case f.Prescription:
		return "Medicines are handed over with your delivery code."
	}
	return ""
}

// checkPreference checks the delivery preference asked for at checkout ("" = HAND_TO_ME).
func checkPreference(s *settings.Store, pref string, f DoorFacts) (string, error) {
	switch pref {
	case "", HandToMe:
		return HandToMe, nil
	case LeaveAtDoor:
		if why := LeaveAtDoorAllowed(f, s.Int("delivery.otp_required_above_paise")); why != "" {
			return "", httpx.Unprocessable("leave_at_door_unavailable", why)
		}
		return LeaveAtDoor, nil
	}
	return "", httpx.BadRequest("bad_delivery_preference", "delivery_preference is HAND_TO_ME or LEAVE_AT_DOOR.")
}

// LeaveAtDoor finishes an order the customer asked to be left at the door, without the code (the
// caller has checked the pilot is at the door and has the proof-of-delivery photo). The conditions
// are checked again, as the bill may have changed since checkout.
func (s *Service) LeaveAtDoor(ctx context.Context, tx pgx.Tx, pilotID, orderID string) error {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.PilotID == nil || *o.PilotID != pilotID || o.Kind != KindGoods {
		return httpx.NotFound("Order not found.")
	}
	var pref string
	var rx bool
	if err := tx.QueryRow(ctx, `SELECT delivery_preference, prescription_id IS NOT NULL FROM orders WHERE id::text = $1`, o.ID).Scan(&pref, &rx); err != nil {
		return err
	}
	facts := DoorFacts{TotalPaise: o.TotalPaise, PaymentMethod: o.PaymentMethod, ProOnly: o.ProOnly, HighValue: o.HasHighValue, Prescription: rx}
	if pref != LeaveAtDoor || o.PaymentStatus != "paid" || LeaveAtDoorAllowed(facts, s.Settings.Int("delivery.otp_required_above_paise")) != "" {
		return httpx.Conflict("code_needed", "Hand this order over with the customer's delivery code.")
	}
	return s.finishDelivery(ctx, tx, o, pilotID, "left at the door with a photo")
}
