// Package ai talks to large language model providers (Anthropic Claude, Google Gemini,
// xAI Grok, OpenAI, and local models such as Ollama or LM Studio) through one small,
// provider-neutral interface.
//
// The rest of the system only sees the types in this file. Each provider has its own file
// that turns these types into that provider's request format and back.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Role says who wrote a message in a conversation.
type Role string

// The two conversation roles. System instructions go in Request.System, not in a message.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// ToolSpec describes one tool the model may call: its name, what it does, and the JSON
// Schema of its input.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema"`
}

// ToolCall is a request from the model to run one tool with some input.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult is our answer to one ToolCall.
type ToolResult struct {
	CallID  string `json:"call_id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	IsError bool   `json:"is_error,omitempty"`
}

// Message is one turn of a conversation.
//
// Assistant turns also keep Raw: the provider's own copy of the turn, exactly as it was
// received. When the same provider continues the conversation we send Raw back unchanged,
// because some providers require hidden parts (reasoning blocks, signatures) to be returned
// as-is. If the conversation moves to another provider, the plain fields are used instead.
type Message struct {
	Role        Role            `json:"role"`
	Text        string          `json:"text,omitempty"`
	ToolCalls   []ToolCall      `json:"tool_calls,omitempty"`
	ToolResults []ToolResult    `json:"tool_results,omitempty"`
	Provider    string          `json:"provider,omitempty"`
	Model       string          `json:"model,omitempty"`
	Raw         json.RawMessage `json:"raw,omitempty"`
}

// Request is everything sent to the model for one step.
type Request struct {
	System    string     `json:"system"`
	Messages  []Message  `json:"messages"`
	Tools     []ToolSpec `json:"tools"`
	MaxTokens int        `json:"max_tokens"`
}

// Stop reasons, normalised across providers.
const (
	StopEnd       = "end"        // the model finished its answer
	StopToolUse   = "tool_use"   // the model wants tools to run
	StopMaxTokens = "max_tokens" // the answer was cut off at the length limit
	StopRefusal   = "refusal"    // the provider's safety system declined the request
)

// Response is the model's reply to one Request.
type Response struct {
	Message      Message `json:"message"`
	StopReason   string  `json:"stop_reason"`
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
}

// Provider is one configured model at one provider.
type Provider interface {
	// Name is the provider id, for example "anthropic" or "local".
	Name() string
	// Model is the model id in use.
	Model() string
	// Chat sends one request and returns the reply.
	Chat(ctx context.Context, req Request) (Response, error)
	// ListModels returns the model ids this provider offers to the current account.
	ListModels(ctx context.Context) ([]string, error)
}

// RateLimitError means the provider asked us to slow down or our usage limit ran out.
// RetryAt is the earliest time to try again. The harness saves its progress and waits.
type RateLimitError struct {
	Provider string
	RetryAt  time.Time
	Err      error
}

// Error implements error.
func (e *RateLimitError) Error() string {
	return fmt.Sprintf("%s rate limit or usage limit reached; retry after %s: %v",
		e.Provider, e.RetryAt.Format(time.RFC3339), e.Err)
}

// Unwrap gives the underlying error.
func (e *RateLimitError) Unwrap() error { return e.Err }

// AsRateLimit reports whether err is (or wraps) a RateLimitError.
func AsRateLimit(err error) (*RateLimitError, bool) {
	var rl *RateLimitError
	if errors.As(err, &rl) {
		return rl, true
	}
	return nil, false
}

// retryAfter turns a Retry-After header value (seconds, or an HTTP date) into a time.
// When the header is missing or unreadable it waits fallback.
func retryAfter(header string, now time.Time, fallback time.Duration) time.Time {
	if header != "" {
		var secs int
		if _, err := fmt.Sscanf(header, "%d", &secs); err == nil && secs >= 0 {
			return now.Add(time.Duration(secs) * time.Second)
		}
		if t, err := time.Parse(time.RFC1123, header); err == nil {
			return t
		}
	}
	return now.Add(fallback)
}

// defaultRateLimitWait is used when a provider says "too many requests" without saying
// how long to wait.
const defaultRateLimitWait = 60 * time.Second

// maxResultChars caps how much tool output is sent to a model in one result, so one huge
// log file cannot use up the whole context window.
const maxResultChars = 40_000

// clip shortens s to at most n characters, marking the cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n…[cut: output was longer than " + fmt.Sprint(n) + " characters]"
}
