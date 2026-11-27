package httpx

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// Validator collects input problems so the user sees all of them at once.
type Validator struct {
	problems map[string]string
}

// Check records msg for field when ok is false.
func (v *Validator) Check(ok bool, field, msg string) {
	if ok {
		return
	}
	if v.problems == nil {
		v.problems = map[string]string{}
	}
	if _, exists := v.problems[field]; !exists {
		v.problems[field] = msg
	}
}

// Text checks that a trimmed string has between min and max characters and returns it trimmed.
func (v *Validator) Text(field, value string, min, max int) string {
	value = strings.TrimSpace(value)
	n := utf8.RuneCountInString(value)
	v.Check(n >= min, field, fmt.Sprintf("must be at least %d characters", min))
	v.Check(n <= max, field, fmt.Sprintf("must be at most %d characters", max))
	v.Check(!strings.ContainsAny(value, "\x00"), field, "contains invalid characters")
	return value
}

// URL checks that value is empty or an absolute http(s) URL (blocks javascript: and data: links).
func (v *Validator) URL(field, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	u, err := url.Parse(value)
	v.Check(err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && len(value) <= 1000,
		field, "must be a valid http(s) link")
	return value
}

// Err returns a 422 error listing every problem, or nil when the input is valid.
func (v *Validator) Err() error {
	if len(v.problems) == 0 {
		return nil
	}
	details := make(map[string]any, len(v.problems))
	for k, msg := range v.problems {
		details[k] = msg
	}
	return &Error{Status: 422, Code: "validation_failed", Message: "Please fix the highlighted fields.", Details: details}
}
