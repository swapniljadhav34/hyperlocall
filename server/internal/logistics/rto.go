package logistics

// Parcel RTO (return to origin): the receiver cannot be reached, refuses, or the address is wrong, so
// the pilot takes the parcel back to the sender. The sender gives the pilot an RTO code at the door;
// the sender then owes the pilot the RTO fee directly (HyperLocall never handles it). The way back
// is a return leg: it holds and uses no dispatch tokens (the outbound job's hold is used once, as for
// any job the pilot completed).

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/httpx"
	"hyperlocall/internal/orders"
	"hyperlocall/internal/pilotdues"
	"hyperlocall/internal/settings"
	"hyperlocall/internal/tokens"
)

// init registers the RTO setting.
func init() {
	settings.Register(settings.Def{Key: "parcel.rto_pay_paise", Group: "Parcels", Kind: settings.KindNumber, Unit: "paise", Default: "2000",
		Min: 0, Max: 100_000, Label: "Pilot pay for taking a parcel back to the sender",
		Help: "Paid by the sender directly to the pilot when the parcel comes back. The way back uses no dispatch tokens."})
}

// rtoReasons are why a parcel goes back.
var rtoReasons = []string{"receiver_unreachable", "receiver_refused", "address_wrong"}

// StartRTO turns a picked-up parcel back to its sender (its pilot only) and makes the RTO code the
// sender will give at the door.
func (s *Service) StartRTO(ctx context.Context, tx pgx.Tx, pilotID, orderID, reason string) error {
	if !slices.Contains(rtoReasons, reason) {
		return httpx.Unprocessable("bad_reason", "Say why: receiver_unreachable, receiver_refused or address_wrong.")
	}
	o, err := s.Orders.Lock(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.Kind != orders.KindParcel || o.PilotID == nil || *o.PilotID != pilotID {
		return httpx.NotFound("Order not found.")
	}
	if err := s.Orders.Move(ctx, tx, o, "returning_to_sender", "pilot", pilotID, "RTO: "+reason); err != nil {
		return err
	}
	sealed, err := s.Orders.SealCode(orders.RandomDigits(4))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET return_code_sealed = $2, return_code_tries = 0 WHERE id::text = $1`, orderID, sealed); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE logistics_jobs SET rto_reason = $2 WHERE order_id::text = $1`, orderID, reason)
	return err
}

// FinishRTO is the pilot handing the parcel back to the sender with the sender's RTO code. The sender
// then owes the pilot the RTO fee (a direct due), and the outbound job's token hold is used.
func (s *Service) FinishRTO(ctx context.Context, tx pgx.Tx, pilotID, orderID, code string) error {
	o, err := s.Orders.Lock(ctx, tx, orderID)
	if err != nil {
		return err
	}
	if o.Kind != orders.KindParcel || o.PilotID == nil || *o.PilotID != pilotID || o.Status != "returning_to_sender" {
		return httpx.NotFound("Order not found.")
	}
	var sealed string
	var tries int
	if err := tx.QueryRow(ctx, `SELECT return_code_sealed, return_code_tries FROM orders WHERE id::text = $1`, orderID).Scan(&sealed, &tries); err != nil {
		return err
	}
	if int64(tries) >= s.Settings.Int("orders.code_tries") {
		return httpx.TooMany("Too many wrong codes. Please call support.")
	}
	if !s.Orders.CodeMatches(sealed, code) {
		if _, err := tx.Exec(ctx, `UPDATE orders SET return_code_tries = return_code_tries + 1 WHERE id::text = $1`, orderID); err != nil {
			return err
		}
		return orders.WrongCode()
	}
	if err := s.Orders.Move(ctx, tx, o, "returned_to_sender", "pilot", pilotID, "parcel back with the sender"); err != nil {
		return err
	}
	if err := pilotdues.Owe(ctx, tx, orderID, pilotID, pilotdues.PayerCustomer, o.UserID, pilotdues.ReasonRTO, s.Settings.Int("parcel.rto_pay_paise")); err != nil {
		return err
	}
	if _, err := tokens.ConsumePilot(ctx, tx, orderID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE trip_stops SET done_at = now() WHERE order_id::text = $1 AND done_at IS NULL`, orderID)
	return err
}
