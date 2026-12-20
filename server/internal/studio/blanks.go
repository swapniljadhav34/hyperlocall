package studio

import "encoding/json"

// The Studio writes every setting of a block, like a form with all its boxes: a setting left
// alone is saved blank ("" or words with every language empty) and means "use the usual value".
// Checks and apps never see blanks: they are dropped before a block is checked or compiled, and
// put back into the saved page afterwards so it keeps every setting.

// isBlank is "" or null, or words whose every language is empty.
func isBlank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case map[string]any:
		if len(x) == 0 {
			return false
		}
		for k, w := range x {
			s, ok := w.(string)
			if !ok || s != "" || len(k) != 2 {
				return false
			}
		}
		return true
	}
	return false
}

// withoutBlanks is a deep copy of v with blank settings left out of every map.
func withoutBlanks(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, w := range x {
			if !isBlank(w) {
				out[k] = withoutBlanks(w)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, w := range x {
			out[i] = withoutBlanks(w)
		}
		return out
	}
	return v
}

// putBlanksBack copies the blank settings of orig into dst (both from the same block's settings).
func putBlanksBack(dst, orig any) {
	switch o := orig.(type) {
	case map[string]any:
		d, ok := dst.(map[string]any)
		if !ok {
			return
		}
		for k, w := range o {
			if isBlank(w) {
				if _, has := d[k]; !has {
					d[k] = w
				}
				continue
			}
			putBlanksBack(d[k], w)
		}
	case []any:
		d, ok := dst.([]any)
		if !ok || len(d) != len(o) {
			return
		}
		for i := range o {
			putBlanksBack(d[i], o[i])
		}
	}
}

// propsWithoutBlanks is the block's settings as checks and apps see them. Settings decoded from
// JSON are plain maps and lists; anything else is first turned into them.
func propsWithoutBlanks(p map[string]any) map[string]any {
	if p == nil {
		return nil
	}
	var plain map[string]any
	if raw, err := json.Marshal(p); err == nil && json.Unmarshal(raw, &plain) == nil {
		return withoutBlanks(plain).(map[string]any)
	}
	return withoutBlanks(p).(map[string]any)
}

// dropBlanks removes blank settings from compiled blocks, so apps only get real values.
func dropBlanks(blocks []Block) {
	for i := range blocks {
		blocks[i].Props = propsWithoutBlanks(blocks[i].Props)
		if blocks[i].Props == nil {
			blocks[i].Props = map[string]any{}
		}
	}
}
