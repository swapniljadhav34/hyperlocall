// Package idem makes write requests safe to retry. Every money action (placing an order, paying,
// refunding, topping up credits, payouts) runs through Do with the caller's Idempotency-Key.
//
// How it works: inside one database transaction, Do first claims the (scope, key) row, then runs
// the action, then saves the answer in that row. Because the claim and the action commit together:
//   - a retry after success gets the saved answer and the action does not run again;
//   - a retry while the first attempt is still running waits for it, then gets its answer;
//   - if the action fails, nothing is saved, so a retry may try again;
//   - the same key sent with a different request body is refused (it is a client bug).
package idem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// Result is what an action returns: the HTTP status and the JSON body to send.
type Result struct {
	// Status is the HTTP status code (for example 201).
	Status int
	// Body is encoded as the JSON response.
	Body any
}

// Saved is a result read back from the database (the body is already JSON).
type Saved struct {
	// Status is the HTTP status code that was sent the first time.
	Status int
	// Body is the JSON response that was sent the first time.
	Body json.RawMessage
	// Replayed is true when this answer comes from an earlier request.
	Replayed bool
}

// ErrKeyReused means the same Idempotency-Key was sent with a different request.
var ErrKeyReused = httpx.Unprocessable("idempotency_key_reused", "This Idempotency-Key was already used for a different request.")

// HashRequest returns the fingerprint of a request body, used to spot a key reused for another request.
func HashRequest(body any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// Do runs action at most once for (scope, key). scope names who and what, for example
// "customer:42:place_order", so two people can never collide on a key. requestHash comes from
// HashRequest. action runs inside the same transaction as the claim and must use tx for its writes.
func Do(ctx context.Context, starter db.TxStarter, scope, key, requestHash string,
	action func(tx pgx.Tx) (Result, error)) (Saved, error) {
	var out Saved
	err := db.WithTx(ctx, starter, func(tx pgx.Tx) error {
		// Claim the key. If another transaction holds an uncommitted claim, this waits for it.
		tag, err := tx.Exec(ctx, `INSERT INTO idempotency_keys (scope, key, request_hash, status_code)
			VALUES ($1, $2, $3, 0) ON CONFLICT (scope, key) DO NOTHING`, scope, key, requestHash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			// Already done (and committed) earlier: replay the saved answer.
			var savedHash, savedBody string
			if err := tx.QueryRow(ctx, `SELECT request_hash, status_code, response FROM idempotency_keys
				WHERE scope = $1 AND key = $2`, scope, key).Scan(&savedHash, &out.Status, &savedBody); err != nil {
				return err
			}
			out.Body = json.RawMessage(savedBody)
			if savedHash != requestHash {
				return ErrKeyReused
			}
			out.Replayed = true
			return nil
		}

		res, err := action(tx)
		if err != nil {
			return err
		}
		body, err := json.Marshal(res.Body)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE idempotency_keys SET status_code = $3, response = $4 WHERE scope = $1 AND key = $2`,
			scope, key, res.Status, string(body)); err != nil {
			return err
		}
		out = Saved{Status: res.Status, Body: body}
		return nil
	})
	if err != nil {
		return Saved{}, err
	}
	return out, nil
}

// DeleteOlderThan removes records older than age (a housekeeping job calls it daily).
func DeleteOlderThan(ctx context.Context, q db.Querier, age time.Duration) (int64, error) {
	if age < time.Hour {
		return 0, errors.New("refusing to delete idempotency records younger than one hour")
	}
	tag, err := q.Exec(ctx, `DELETE FROM idempotency_keys WHERE created_at < now() - $1::interval`,
		fmt.Sprintf("%d seconds", int64(age.Seconds())))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
