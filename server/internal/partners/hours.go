package partners

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// India is the time zone every store's hours are written in.
var India = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+1800) // India has no daylight saving
	}
	return loc
}()

// weekdayKeys are the keys of the weekly hours, Sunday first (time.Weekday order).
var weekdayKeys = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// maxWindowsPerDay limits how many opening windows one day may have.
const maxWindowsPerDay = 4

// Window is one opening window in minutes after midnight. End may be smaller than Start: then the
// window runs past midnight into the next day (for example 18:00–02:00).
type Window struct {
	Start, End int
}

// Hours is a store's weekly opening hours, by weekday (0 = Sunday).
type Hours [7][]Window

// parseClock reads "HH:MM" (00:00 to 24:00) into minutes after midnight.
func parseClock(s string) (int, error) {
	hh, mm, ok := strings.Cut(s, ":")
	if !ok || len(hh) != 2 || len(mm) != 2 {
		return 0, fmt.Errorf("time %q must look like 09:30", s)
	}
	h, err1 := strconv.Atoi(hh)
	m, err2 := strconv.Atoi(mm)
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m != 0) {
		return 0, fmt.Errorf("time %q is not a real time", s)
	}
	return h*60 + m, nil
}

// ParseHours reads and checks weekly hours written as {"mon":[["07:00","13:00"],["16:00","02:00"]]}.
// A missing day means closed that day. Windows of one day may not overlap.
func ParseHours(raw json.RawMessage) (Hours, error) {
	var h Hours
	if len(raw) == 0 || string(raw) == "null" {
		return h, nil
	}
	var in map[string][][2]string
	if err := json.Unmarshal(raw, &in); err != nil {
		return h, fmt.Errorf("hours must look like {\"mon\": [[\"09:00\", \"21:00\"]]}")
	}
	for key, windows := range in {
		day := -1
		for i, k := range weekdayKeys {
			if k == key {
				day = i
			}
		}
		if day < 0 {
			return h, fmt.Errorf("unknown day %q (use sun, mon, tue, wed, thu, fri, sat)", key)
		}
		if len(windows) > maxWindowsPerDay {
			return h, fmt.Errorf("%s: at most %d opening windows a day", key, maxWindowsPerDay)
		}
		for _, w := range windows {
			start, err := parseClock(w[0])
			if err != nil {
				return h, fmt.Errorf("%s: %v", key, err)
			}
			end, err := parseClock(w[1])
			if err != nil {
				return h, fmt.Errorf("%s: %v", key, err)
			}
			if start == end || start == 24*60 {
				return h, fmt.Errorf("%s: a window must have different start and end times", key)
			}
			h[day] = append(h[day], Window{Start: start, End: end})
		}
		sort.Slice(h[day], func(i, j int) bool { return h[day][i].Start < h[day][j].Start })
		for i := 1; i < len(h[day]); i++ {
			prev := h[day][i-1]
			if prev.End < prev.Start || prev.End > h[day][i].Start {
				return h, fmt.Errorf("%s: opening windows overlap", key)
			}
		}
	}
	return h, nil
}

// Encode writes hours back in their JSON form.
func (h Hours) Encode() json.RawMessage {
	out := map[string][][2]string{}
	for day, windows := range h {
		for _, w := range windows {
			out[weekdayKeys[day]] = append(out[weekdayKeys[day]], [2]string{clock(w.Start), clock(w.End)})
		}
	}
	raw, _ := json.Marshal(out)
	return raw
}

// clock turns minutes after midnight into "HH:MM".
func clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// Empty reports whether no opening windows are set at all.
func (h Hours) Empty() bool {
	for _, w := range h {
		if len(w) > 0 {
			return false
		}
	}
	return true
}

// OpenAt reports whether the hours include moment t (in India time). holidays lists closed dates
// ("2026-11-14"); a window that started the evening before a holiday still runs past midnight.
func (h Hours) OpenAt(t time.Time, holidays map[string]bool) bool {
	t = t.In(India)
	minute := t.Hour()*60 + t.Minute()
	today := int(t.Weekday())
	if !holidays[t.Format("2006-01-02")] {
		for _, w := range h[today] {
			if w.End > w.Start && minute >= w.Start && minute < w.End {
				return true
			}
			if w.End < w.Start && minute >= w.Start { // tonight's part of a window past midnight
				return true
			}
		}
	}
	// The early-morning part of yesterday's window that ran past midnight.
	yesterday := t.AddDate(0, 0, -1)
	if !holidays[yesterday.Format("2006-01-02")] {
		for _, w := range h[int(yesterday.Weekday())] {
			if w.End < w.Start && minute < w.End {
				return true
			}
		}
	}
	return false
}
