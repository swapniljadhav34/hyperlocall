package studio

// Block "When" settings, on any block's props:
//   - show_from, show_until: the block shows only inside this window (RFC 3339 times);
//   - show_hours: [from, to] hours of the day in India (0-24); from > to runs past midnight;
//   - show_to: "everyone" (the usual), "new" (no delivered order yet, or not signed in) or
//     "returning" (at least one delivered order);
//   - hide_empty: the block is left out when its list (and its legos' lists) came back empty.
//
// The Studio preview shows every block whatever these say, so the team can still see and edit a
// block that is scheduled for later or meant for other customers.

import (
	"context"
	"time"
)

// ShowToValues are who a block may be shown to.
var ShowToValues = []string{"everyone", "new", "returning"}

// checkWhen checks a block's "When" settings.
func checkWhen(w string, p map[string]any) error {
	var from, until time.Time
	for _, k := range []string{"show_from", "show_until"} {
		v, ok := p[k]
		if !ok {
			continue
		}
		s, _ := v.(string)
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return bad(w + ": " + k + " is a date and time.")
		}
		if k == "show_from" {
			from = t
		} else {
			until = t
		}
	}
	if !from.IsZero() && !until.IsZero() && !until.After(from) {
		return bad(w + ": it must stop showing after it starts.")
	}
	if v, ok := p["show_hours"]; ok {
		list, ok := v.([]any)
		if !ok || len(list) != 2 {
			return bad(w + ": show_hours is [from, to] hours.")
		}
		for _, x := range list {
			if n, ok := asInt(x); !ok || n < 0 || n > 24 {
				return bad(w + ": hours go from 0 to 24.")
			}
		}
	}
	if err := enumProp(w, p, "show_to", ShowToValues); err != nil {
		return err
	}
	if v, ok := p["hide_empty"]; ok {
		if _, isBool := v.(bool); !isBool {
			return bad(w + ": hide_empty is on or off.")
		}
	}
	return nil
}

// showNow reports whether a block's "When" settings let it show to v at now.
func (s *Service) showNow(ctx context.Context, v *viewer, p map[string]any, now time.Time) bool {
	if v.preview {
		return true
	}
	if raw, ok := p["show_from"].(string); ok && raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil && now.Before(t) {
			return false
		}
	}
	if raw, ok := p["show_until"].(string); ok && raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil && !now.Before(t) {
			return false
		}
	}
	if list, ok := p["show_hours"].([]any); ok && len(list) == 2 {
		from, _ := asInt(list[0])
		to, _ := asInt(list[1])
		h := int64(now.In(india).Hour())
		in := from <= to && h >= from && h < to || from > to && (h >= from || h < to)
		if from != to && !in {
			return false
		}
	}
	switch to, _ := p["show_to"].(string); to {
	case "new":
		return !s.isBuyer(ctx, v)
	case "returning":
		return s.isBuyer(ctx, v)
	}
	return true
}

// isBuyer reports whether the viewer has a delivered order (asked once per request).
func (s *Service) isBuyer(ctx context.Context, v *viewer) bool {
	if v.buyer != nil {
		return *v.buyer
	}
	yes := false
	if v.userID != "" && s.Pool != nil {
		_ = s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE user_id::text = $1 AND status IN ('delivered','rated','settled'))`,
			v.userID).Scan(&yes)
	}
	v.buyer = &yes
	return yes
}

// hideWhenEmpty reports whether a block asks to be left out when its items came back empty.
func hideWhenEmpty(p map[string]any) bool {
	b, _ := p["hide_empty"].(bool)
	return b
}

// empty reports whether a hydration has no items, its legos' lists included.
func (h Hydration) empty() bool {
	if len(h.Products) > 0 || len(h.Categories) > 0 || len(h.Stores) > 0 || len(h.Services) > 0 || len(h.Brands) > 0 {
		return false
	}
	for _, p := range h.Parts {
		if !p.empty() {
			return false
		}
	}
	return true
}
