package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// anthropicProvider calls Claude through the official Anthropic Go SDK.
type anthropicProvider struct {
	settings Settings
	client   anthropic.Client
}

// newAnthropic builds the Claude provider. The SDK retries short network errors itself.
func newAnthropic(s Settings, httpClient *http.Client) *anthropicProvider {
	opts := []option.RequestOption{
		option.WithAPIKey(s.APIKey),
		option.WithHTTPClient(httpClient),
		option.WithMaxRetries(2),
	}
	if s.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(s.BaseURL))
	}
	return &anthropicProvider{settings: s, client: anthropic.NewClient(opts...)}
}

// Name implements Provider.
func (p *anthropicProvider) Name() string { return ProviderAnthropic }

// Model implements Provider.
func (p *anthropicProvider) Model() string { return p.settings.Model }

// fallbackModels are the Claude models that accept the server-side "fallbacks" option.
// When one of them declines a request for safety reasons, the API re-runs it on a suitable
// fallback model inside the same call, so a false positive does not stop the harness.
var fallbackModels = map[string]bool{
	"claude-fable-5-2": true, "claude-fable-5-1": true,
	"claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
}

// Chat implements Provider.
func (p *anthropicProvider) Chat(ctx context.Context, req Request) (Response, error) {
	params := anthropic.BetaMessageNewParams{
		Model:     p.settings.Model,
		MaxTokens: int64(maxTokens(req.MaxTokens)),
		Messages:  p.messages(req.Messages),
		Tools:     anthropicTools(req.Tools),
	}
	if req.System != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: req.System}}
	}
	// Effort controls how hard Claude thinks. "default" leaves the model's own default.
	if p.settings.Effort != "" && p.settings.Effort != "default" {
		params.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(p.settings.Effort)}
	}
	if fallbackModels[p.settings.Model] {
		params.Betas = append(params.Betas, anthropic.AnthropicBetaServerSideFallback2026_07_01)
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}

	msg, err := p.client.Beta.Messages.New(ctx, params)
	if err != nil {
		return Response{}, p.wrapError(err)
	}
	return p.toResponse(msg)
}

// toResponse turns Claude's reply into our neutral Response.
func (p *anthropicProvider) toResponse(msg *anthropic.BetaMessage) (Response, error) {
	out := Message{
		Role:     RoleAssistant,
		Provider: ProviderAnthropic,
		Model:    string(msg.Model),
		Raw:      json.RawMessage(msg.RawJSON()),
	}
	var texts []string
	for _, block := range msg.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			texts = append(texts, b.Text)
		case anthropic.BetaToolUseBlock:
			input := b.JSON.Input.Raw()
			if input == "" {
				input = "{}"
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Input: json.RawMessage(input)})
		}
	}
	out.Text = strings.Join(texts, "\n")

	stop := StopEnd
	switch msg.StopReason {
	case anthropic.BetaStopReasonToolUse:
		stop = StopToolUse
	case anthropic.BetaStopReasonMaxTokens:
		stop = StopMaxTokens
	case anthropic.BetaStopReasonRefusal:
		stop = StopRefusal
	}
	return Response{
		Message:      out,
		StopReason:   stop,
		InputTokens:  int(msg.Usage.InputTokens),
		OutputTokens: int(msg.Usage.OutputTokens),
	}, nil
}

// messages converts our history into Claude's format. Claude's own earlier turns are sent
// back exactly as received (from Raw), so the conversation stays append-only.
func (p *anthropicProvider) messages(history []Message) []anthropic.BetaMessageParam {
	out := make([]anthropic.BetaMessageParam, 0, len(history))
	for _, m := range history {
		if m.Role == RoleAssistant {
			if m.Provider == ProviderAnthropic && len(m.Raw) > 0 {
				var prev anthropic.BetaMessage
				if err := json.Unmarshal(m.Raw, &prev); err == nil {
					out = append(out, prev.ToParam())
					continue
				}
			}
			// The turn came from another provider: rebuild it from the plain fields.
			var blocks []anthropic.BetaContentBlockParamUnion
			if m.Text != "" {
				blocks = append(blocks, anthropic.NewBetaTextBlock(m.Text))
			}
			for _, c := range m.ToolCalls {
				var input any = map[string]any{}
				_ = json.Unmarshal(c.Input, &input)
				blocks = append(blocks, anthropic.NewBetaToolUseBlock(c.ID, input, c.Name))
			}
			if len(blocks) == 0 {
				blocks = append(blocks, anthropic.NewBetaTextBlock("(no text)"))
			}
			out = append(out, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks}})
			continue
		}
		var blocks []anthropic.BetaContentBlockParamUnion
		// All tool results for one assistant turn go in a single user message.
		for _, r := range m.ToolResults {
			blocks = append(blocks, anthropic.NewBetaToolResultBlock(r.CallID, clip(r.Content, maxResultChars), r.IsError))
		}
		if m.Text != "" {
			blocks = append(blocks, anthropic.NewBetaTextBlock(m.Text))
		}
		if len(blocks) == 0 {
			continue
		}
		out = append(out, anthropic.NewBetaUserMessage(blocks...))
	}
	return out
}

// anthropicTools converts our tool specs into Claude tool definitions.
func anthropicTools(specs []ToolSpec) []anthropic.BetaToolUnionParam {
	out := make([]anthropic.BetaToolUnionParam, 0, len(specs))
	for _, s := range specs {
		schema := anthropic.BetaToolInputSchemaParam{Properties: s.Schema["properties"]}
		if req, ok := s.Schema["required"].([]string); ok {
			schema.Required = req
		}
		tool := anthropic.BetaToolParam{
			Name:        s.Name,
			Description: anthropic.String(s.Description),
			InputSchema: schema,
		}
		out = append(out, anthropic.BetaToolUnionParam{OfTool: &tool})
	}
	return out
}

// wrapError turns "slow down" and "overloaded" answers into a RateLimitError so the
// harness knows to wait and continue later instead of giving up.
func (p *anthropicProvider) wrapError(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		now := time.Now()
		header := ""
		if apiErr.Response != nil {
			header = apiErr.Response.Header.Get("retry-after")
		}
		switch apiErr.StatusCode {
		case http.StatusTooManyRequests:
			return &RateLimitError{Provider: ProviderAnthropic, RetryAt: retryAfter(header, now, defaultRateLimitWait), Err: err}
		case 529: // Anthropic uses 529 when the service is overloaded.
			return &RateLimitError{Provider: ProviderAnthropic, RetryAt: retryAfter(header, now, 30*time.Second), Err: err}
		}
		return fmt.Errorf("claude request failed (%d): %w", apiErr.StatusCode, err)
	}
	return fmt.Errorf("claude request failed: %w", err)
}

// ListModels implements Provider using the Models API.
func (p *anthropicProvider) ListModels(ctx context.Context) ([]string, error) {
	pager := p.client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	var ids []string
	for pager.Next() {
		ids = append(ids, pager.Current().ID)
	}
	if err := pager.Err(); err != nil {
		return nil, p.wrapError(err)
	}
	return ids, nil
}

// maxTokens picks a safe output limit: 16,000 unless the caller asked for something else.
// Non-streaming requests stay at this size so they finish before HTTP timeouts.
func maxTokens(n int) int {
	if n <= 0 {
		return 16000
	}
	return n
}
