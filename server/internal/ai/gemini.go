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

// gemini talks to the Google Gemini API (generateContent with function calling).
type gemini struct {
	settings Settings
	http     *http.Client
}

// Name implements Provider.
func (p *gemini) Name() string { return ProviderGemini }

// Model implements Provider.
func (p *gemini) Model() string { return p.settings.Model }

// gmContent is one turn in Gemini's format: a role and a list of parts.
type gmContent struct {
	Role  string           `json:"role"`
	Parts []map[string]any `json:"parts"`
}

// Chat implements Provider.
func (p *gemini) Chat(ctx context.Context, req Request) (Response, error) {
	var contents []any
	for _, m := range req.Messages {
		if c := p.encode(m); c != nil {
			contents = append(contents, c)
		}
	}
	body := map[string]any{
		"contents":         contents,
		"generationConfig": map[string]any{"maxOutputTokens": maxTokens(req.MaxTokens)},
	}
	if req.System != "" {
		body["systemInstruction"] = map[string]any{"parts": []any{map[string]any{"text": req.System}}}
	}
	if len(req.Tools) > 0 {
		var decls []any
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{"name": t.Name, "description": t.Description, "parameters": t.Schema})
		}
		body["tools"] = []any{map[string]any{"functionDeclarations": decls}}
	}

	model := strings.TrimPrefix(p.settings.Model, "models/")
	raw, err := p.send(ctx, http.MethodPost, fmt.Sprintf("%s/models/%s:generateContent", p.settings.BaseURL, model), body)
	if err != nil {
		return Response{}, err
	}
	var parsed struct {
		Candidates []struct {
			Content      json.RawMessage `json:"content"`
			FinishReason string          `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		UsageMetadata struct {
			PromptTokenCount     int `json:"promptTokenCount"`
			CandidatesTokenCount int `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Response{}, fmt.Errorf("gemini: unreadable reply: %w", err)
	}
	if len(parsed.Candidates) == 0 {
		if parsed.PromptFeedback.BlockReason != "" {
			return Response{Message: Message{Role: RoleAssistant, Provider: ProviderGemini, Model: model},
				StopReason: StopRefusal}, nil
		}
		return Response{}, fmt.Errorf("gemini: reply had no candidates")
	}
	cand := parsed.Candidates[0]
	var content gmContent
	_ = json.Unmarshal(cand.Content, &content)

	out := Message{Role: RoleAssistant, Provider: ProviderGemini, Model: model, Raw: cand.Content}
	var texts []string
	for i, part := range content.Parts {
		if t, ok := part["text"].(string); ok && part["thought"] != true {
			texts = append(texts, t)
		}
		if fc, ok := part["functionCall"].(map[string]any); ok {
			name, _ := fc["name"].(string)
			args, _ := json.Marshal(fc["args"])
			if string(args) == "null" {
				args = []byte("{}")
			}
			id, _ := fc["id"].(string)
			if id == "" {
				// Older Gemini models do not give calls an id; make a stable one.
				id = fmt.Sprintf("call_%d_%s", i, name)
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: id, Name: name, Input: args})
		}
	}
	out.Text = strings.Join(texts, "\n")

	stop := StopEnd
	switch {
	case len(out.ToolCalls) > 0:
		stop = StopToolUse
	case cand.FinishReason == "MAX_TOKENS":
		stop = StopMaxTokens
	case cand.FinishReason == "SAFETY" || cand.FinishReason == "PROHIBITED_CONTENT" || cand.FinishReason == "BLOCKLIST":
		stop = StopRefusal
	}
	return Response{Message: out, StopReason: stop,
		InputTokens: parsed.UsageMetadata.PromptTokenCount, OutputTokens: parsed.UsageMetadata.CandidatesTokenCount}, nil
}

// encode turns one of our messages into a Gemini turn. Gemini's own turns are sent back
// unchanged, because they can carry "thought signatures" that must be returned as-is.
func (p *gemini) encode(m Message) any {
	if m.Role == RoleAssistant {
		if m.Provider == ProviderGemini && len(m.Raw) > 0 {
			return m.Raw
		}
		c := gmContent{Role: "model"}
		if m.Text != "" {
			c.Parts = append(c.Parts, map[string]any{"text": m.Text})
		}
		for _, call := range m.ToolCalls {
			var args any = map[string]any{}
			_ = json.Unmarshal(call.Input, &args)
			c.Parts = append(c.Parts, map[string]any{"functionCall": map[string]any{"name": call.Name, "args": args}})
		}
		if len(c.Parts) == 0 {
			c.Parts = append(c.Parts, map[string]any{"text": "(no text)"})
		}
		return c
	}
	c := gmContent{Role: "user"}
	for _, r := range m.ToolResults {
		resp := map[string]any{"content": clip(r.Content, maxResultChars)}
		if r.IsError {
			resp = map[string]any{"error": clip(r.Content, maxResultChars)}
		}
		c.Parts = append(c.Parts, map[string]any{"functionResponse": map[string]any{"name": r.Name, "response": resp}})
	}
	if m.Text != "" {
		c.Parts = append(c.Parts, map[string]any{"text": m.Text})
	}
	if len(c.Parts) == 0 {
		return nil
	}
	return c
}

// ListModels implements Provider: models that can generate content.
func (p *gemini) ListModels(ctx context.Context) ([]string, error) {
	raw, err := p.send(ctx, http.MethodGet, p.settings.BaseURL+"/models?pageSize=200", nil)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("gemini: unreadable model list: %w", err)
	}
	var ids []string
	for _, m := range parsed.Models {
		if contains(m.Methods, "generateContent") {
			ids = append(ids, strings.TrimPrefix(m.Name, "models/"))
		}
	}
	return ids, nil
}

// send makes one call to the Gemini API. The key goes in a header, never in the URL,
// so it does not end up in proxy or server logs.
func (p *gemini) send(ctx context.Context, method, url string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", p.settings.APIKey)
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gemini: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &RateLimitError{Provider: ProviderGemini, RetryAt: geminiRetryAt(raw, resp.Header, time.Now()),
			Err: fmt.Errorf("HTTP 429: %s", clip(string(raw), 300))}
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gemini: HTTP %d: %s", resp.StatusCode, clip(string(raw), 500))
	}
	return raw, nil
}

// geminiRetryAt reads the wait time Gemini puts in its error details ("retryDelay": "30s").
func geminiRetryAt(body []byte, h http.Header, now time.Time) time.Time {
	var parsed struct {
		Error struct {
			Details []struct {
				RetryDelay string `json:"retryDelay"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		for _, d := range parsed.Error.Details {
			if dur, err := time.ParseDuration(d.RetryDelay); err == nil && dur > 0 {
				return now.Add(dur)
			}
		}
	}
	return retryAfter(h.Get("Retry-After"), now, defaultRateLimitWait)
}
