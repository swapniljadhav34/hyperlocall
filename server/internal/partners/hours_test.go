package partners

import (
	"testing"
	"time"
)

// at returns a moment in India time.
func at(y int, m time.Month, d, hh, mm int) time.Time { return time.Date(y, m, d, hh, mm, 0, 0, India) }

// TestHoursCrossMidnight covers normal windows, windows past midnight and holidays.
func TestHoursCrossMidnight(t *testing.T) {
	// 2026-11-27 is a Friday.
	h, err := ParseHours([]byte(`{"fri":[["07:00","13:00"],["18:00","02:00"]],"sat":[["09:00","21:00"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		when time.Time
		open bool
		why  string
	}{
		{at(2026, 11, 27, 6, 59), false, "before opening"},
		{at(2026, 11, 27, 7, 0), true, "at opening"},
		{at(2026, 11, 27, 13, 0), false, "lunch break"},
		{at(2026, 11, 27, 23, 30), true, "late evening"},
		{at(2026, 11, 28, 1, 59), true, "Friday's window running into Saturday"},
		{at(2026, 11, 28, 2, 0), false, "after the late window"},
		{at(2026, 11, 28, 9, 0), true, "Saturday"},
		{at(2026, 11, 29, 1, 0), false, "Saturday's window does not run past midnight"},
	}
	for _, c := range cases {
		if got := h.OpenAt(c.when, nil); got != c.open {
			t.Errorf("%s: open = %v", c.why, got)
		}
	}
	// A holiday on Friday closes Friday, including the part past midnight.
	holiday := map[string]bool{"2026-11-27": true}
	if h.OpenAt(at(2026, 11, 27, 8, 0), holiday) || h.OpenAt(at(2026, 11, 28, 1, 0), holiday) {
		t.Error("open on a holiday")
	}
	if !h.OpenAt(at(2026, 11, 28, 10, 0), holiday) {
		t.Error("the day after a holiday must be open")
	}
	// Round trip.
	again, err := ParseHours(h.Encode())
	if err != nil || string(again.Encode()) != string(h.Encode()) {
		t.Fatalf("round trip: %v %v", again, err)
	}
}

// TestHoursRefuseBadInput covers every refused form.
func TestHoursRefuseBadInput(t *testing.T) {
	for _, bad := range []string{
		`{"funday":[["09:00","10:00"]]}`,
		`{"mon":[["9:00","10:00"]]}`,
		`{"mon":[["09:00","25:00"]]}`,
		`{"mon":[["09:00","09:00"]]}`,
		`{"mon":[["09:00","13:00"],["12:00","15:00"]]}`,
		`{"mon":[["18:00","02:00"],["19:00","20:00"]]}`,
		`{"mon":[["01:00","02:00"],["03:00","04:00"],["05:00","06:00"],["07:00","08:00"],["09:00","10:00"]]}`,
		`["mon"]`,
	} {
		if _, err := ParseHours([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if h, err := ParseHours(nil); err != nil || !h.Empty() {
		t.Error("empty hours")
	}
}
