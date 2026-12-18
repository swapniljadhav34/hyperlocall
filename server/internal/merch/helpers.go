package merch

import (
	"regexp"

	"hyperlocall/internal/db"
)

var (
	uuidRe     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	campaignRe = regexp.MustCompile(`^[a-z0-9-]{2,60}$`)
)

// firstErr is err, else fallback.
func firstErr(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}

// nilIfNoRows turns "no rows" into nil.
func nilIfNoRows(err error) error {
	if db.IsNoRows(err) {
		return nil
	}
	return err
}
