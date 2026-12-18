package contracts

// A small YAML writer for the OpenAPI document: block style, every string double-quoted (JSON
// quoting is valid YAML), keys quoted unless they are plain words. Output is deterministic.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// yamlDoc renders an object as a YAML document.
func yamlDoc(o *obj) []byte {
	var b strings.Builder
	yamlObj(&b, o, 0)
	return []byte(b.String())
}

func yamlKey(k string) string {
	if plainKey.MatchString(k) && k != "true" && k != "false" && k != "null" && k != "yes" && k != "no" && k != "on" && k != "off" {
		return k
	}
	return yamlString(k)
}

func yamlString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

func yamlScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return yamlString(x)
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	panic(fmt.Sprintf("contracts: no YAML form for %T", v))
}

func pad(b *strings.Builder, n int) { b.WriteString(strings.Repeat(" ", n)) }

// asList turns the slice kinds the builder uses into []any.
func asList(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out, true
	case []*obj:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

func yamlObj(b *strings.Builder, o *obj, ind int) {
	for _, k := range o.keys {
		pad(b, ind)
		b.WriteString(yamlKey(k))
		b.WriteString(":")
		yamlValue(b, o.vals[k], ind)
	}
}

// yamlValue writes the value after "key:" (the key is at indent ind).
func yamlValue(b *strings.Builder, v any, ind int) {
	if o, ok := v.(*obj); ok {
		if len(o.keys) == 0 {
			b.WriteString(" {}\n")
			return
		}
		b.WriteString("\n")
		yamlObj(b, o, ind+2)
		return
	}
	if list, ok := asList(v); ok {
		if len(list) == 0 {
			b.WriteString(" []\n")
			return
		}
		b.WriteString("\n")
		yamlList(b, list, ind+2)
		return
	}
	b.WriteString(" ")
	b.WriteString(yamlScalar(v))
	b.WriteString("\n")
}

func yamlList(b *strings.Builder, list []any, ind int) {
	for _, item := range list {
		pad(b, ind)
		b.WriteString("-")
		if o, ok := item.(*obj); ok {
			if len(o.keys) == 0 {
				b.WriteString(" {}\n")
				continue
			}
			for i, k := range o.keys {
				if i == 0 {
					b.WriteString(" ")
				} else {
					pad(b, ind+2)
				}
				b.WriteString(yamlKey(k))
				b.WriteString(":")
				yamlValue(b, o.vals[k], ind+2)
			}
			continue
		}
		if inner, ok := asList(item); ok {
			if len(inner) == 0 {
				b.WriteString(" []\n")
				continue
			}
			b.WriteString("\n")
			yamlList(b, inner, ind+2)
			continue
		}
		b.WriteString(" ")
		b.WriteString(yamlScalar(item))
		b.WriteString("\n")
	}
}
