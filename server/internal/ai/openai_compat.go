package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// openAICompat talks to any API that follows the OpenAI "chat completions" format.
// xAI Grok, OpenAI itself, Ollama, LM Studio and vLLM all use this format.
type openAICompat struct {
	settings Settings
	http     *http.Client
}

// Name implements Provider.
func (p *openAICompat) Name() string { return p.settings.Provider }

// Model implements Provider.
func (p *openAICompat) Model() string { return p.settings.Model }

// oaMessage is one message in the OpenAI format.
type oaMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

// oaToolCall is a tool call in the OpenAI format.
type oaToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// oaResponse is the part of a chat-completions reply we read.
type oaResponse struct {
	Choices []struct {
		Message      json.RawMessage `json:"message"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Chat implements Provider.
func (p *openAICompat) Chat(ctx context.Context, req Request) (Response, error) {
	var msgs []any
	if req.System != "" {
		msgs = append(msgs, oaMessage{Role: "system", Content: strPtr(req.System)})
	}
	for _, m := range req.Messages {
		msgs = append(msgs, p.encode(m)...)
	}
	body := map[string]any{
		"model":      p.settings.Model,
		"messages":   msgs,
		"max_tokens": maxTokens(req.MaxTokens),
	}
	if len(req.Tools) > 0 {
		var tools []any
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{
				"type":     "function",
				"function": map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema},
			})
		}
		body["tools"] = tools
	}

	raw, err := p.post(ctx, "/chat/completions", body)
	if err != nil {
		return Response{}, err
	}
	var parsed oaResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("%s: unreadable reply: %w", p.Name(), err)
	}
	if len(parsed.Choices) == 0 {
		return Response{}, fmt.Errorf("%s: reply had no choices", p.Name())
	}
	choice := parsed.Choices[0]
	var m oaMessage
	if err := json.Unmarshal(choice.Message, &m); err != nil {
		return Response{}, fmt.Errorf("%s: unreadable message: %w", p.Name(), err)
	}
	out := Message{Role: RoleAssistant, Provider: p.Name(), Model: p.settings.Model, Raw: choice.Message}
	if m.Content != nil {
		out.Text = *m.Content
	}
	for _, c := range m.ToolCalls {
		args := strings.TrimSpace(c.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: c.ID, Name: c.Function.Name, Input: json.RawMessage(args)})
	}

	stop := StopEnd
	switch {
	case len(out.ToolCalls) > 0 || choice.FinishReason == "tool_calls":
		stop = StopToolUse
	case choice.FinishReason == "length":
		stop = StopMaxTokens
	case choice.FinishReason == "content_filter":
		stop = StopRefusal
	}
	return Response{Message: out, StopReason: stop,
		InputTokens: parsed.Usage.PromptTokens, OutputTokens: parsed.Usage.CompletionTokens}, nil
}

// encode turns one of our messages into one or more OpenAI messages.
func (p *openAICompat) encode(m Message) []any {
	if m.Role == RoleAssistant {
		// Same provider: send its own message back unchanged.
		if m.Provider == p.Name() && len(m.Raw) > 0 {
			return []any{m.Raw}
		}
		msg := oaMessage{Role: "assistant", Content: strPtr(m.Text)}
		for _, c := range m.ToolCalls {
			tc := oaToolCall{ID: c.ID, Type: "function"}
			tc.Function.Name = c.Name
			tc.Function.Arguments = string(c.Input)
			msg.ToolCalls = append(msg.ToolCalls, tc)
		}
		return []any{msg}
	}
	var out []any
	for _, r := range m.ToolResults {
		content := clip(r.Content, maxResultChars)
		if r.IsError {
			content = "ERROR: " + content
		}
		out = append(out, oaMessage{Role: "tool", ToolCallID: r.CallID, Content: strPtr(content)})
	}
	if m.Text != "" {
		out = append(out, oaMessage{Role: "user", Content: strPtr(m.Text)})
	}
	return out
}

// ListModels implements Provider. Local Ollama servers that lack /models are asked through
// Ollama's own /api/tags endpoint instead.
func (p *openAICompat) ListModels(ctx context.Context) ([]string, error) {
	raw, err := p.get(ctx, p.settings.BaseURL+"/models")
	if err == nil {
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(raw, &parsed) == nil && len(parsed.Data) > 0 {
			ids := make([]string, 0, len(parsed.Data))
			for _, d := range parsed.Data {
				ids = append(ids, d.ID)
			}
			return ids, nil
		}
	}
	if p.settings.Provider == ProviderLocal {
		return ollamaTags(ctx, p.http, p.settings.BaseURL)
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%s returned no models", p.Name())
}

// ollamaTags lists models through Ollama's native API (base ".../v1" becomes ".../api/tags").
func ollamaTags(ctx context.Context, client *http.Client, base string) ([]string, error) {
	root := strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("no models found at %s", root)
	}
	ids := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		ids = append(ids, m.Name)
	}
	return ids, nil
}

// post sends a JSON request and returns the body of a successful reply.
func (p *openAICompat) post(ctx context.Context, path string, body any) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.settings.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return p.do(req)
}

// get sends a GET request and returns the body of a successful reply.
func (p *openAICompat) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return p.do(req)
}

// do adds the API key, sends the request, and turns limit answers into RateLimitError.
func (p *openAICompat) do(req *http.Request) ([]byte, error) {
	if p.settings.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.settings.APIKey)
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Name(), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &RateLimitError{Provider: p.Name(), RetryAt: openAIRetryAt(resp.Header, time.Now()),
			Err: fmt.Errorf("HTTP 429: %s", clip(string(raw), 300))}
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s: HTTP %d: %s", p.Name(), resp.StatusCode, clip(string(raw), 500))
	}
	return raw, nil
}

// openAIRetryAt reads how long to wait from Retry-After, or from the reset headers that
// OpenAI-style APIs send (values like "20s" or "6m0s").
func openAIRetryAt(h http.Header, now time.Time) time.Time {
	if v := h.Get("Retry-After"); v != "" {
		return retryAfter(v, now, defaultRateLimitWait)
	}
	longest := time.Duration(0)
	for _, name := range []string{"x-ratelimit-reset-requests", "x-ratelimit-reset-tokens"} {
		if d, err := time.ParseDuration(h.Get(name)); err == nil && d > longest {
			longest = d
		}
	}
	if longest > 0 {
		return now.Add(longest)
	}
	return now.Add(defaultRateLimitWait)
}

// strPtr returns a pointer to s (the OpenAI format needs "content": null support).
func strPtr(s string) *string { return &s }
