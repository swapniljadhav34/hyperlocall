package ai

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider ids accepted in the admin settings.
const (
	ProviderAnthropic = "anthropic" // Claude, through the official Anthropic SDK
	ProviderGemini    = "gemini"    // Google Gemini API
	ProviderXAI       = "xai"       // xAI Grok (OpenAI-compatible API)
	ProviderOpenAI    = "openai"    // OpenAI
	ProviderLocal     = "local"     // a model on this computer or the local network (Ollama, LM Studio, vLLM…)
)

// Providers lists every provider id, in the order shown in the admin panel.
var Providers = []string{ProviderAnthropic, ProviderGemini, ProviderXAI, ProviderOpenAI, ProviderLocal}

// DefaultModels is the model picked when the admin has not chosen one. Only Claude has a
// fixed default; for the others the admin picks from the live list the provider returns,
// so we never send a model name that has been retired.
var DefaultModels = map[string]string{
	ProviderAnthropic: "claude-opus-5-5",
}

// DefaultBaseURLs is where each provider's API lives unless the admin changes it.
var DefaultBaseURLs = map[string]string{
	ProviderAnthropic: "", // the SDK's own default
	ProviderGemini:    "https://generativelanguage.googleapis.com/v1beta",
	ProviderXAI:       "https://api.x.ai/v1",
	ProviderOpenAI:    "https://api.openai.com/v1",
	ProviderLocal:     "http://localhost:11434/v1", // Ollama's OpenAI-compatible endpoint
}

// EffortLevels are the thinking-effort choices for providers that support them (Claude).
// "default" sends nothing and lets the model use its own default. Other providers ignore it.
var EffortLevels = []string{"default", "low", "medium", "high", "xhigh", "max"}

// Settings is what the admin chooses in the "AI operations" screen.
type Settings struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"-"` // never sent back to the browser
	Effort   string `json:"effort"`
}

// Validate checks the settings and fills in defaults. It does not call the provider.
func (s *Settings) Validate() error {
	s.Provider = strings.TrimSpace(strings.ToLower(s.Provider))
	if !contains(Providers, s.Provider) {
		return fmt.Errorf("unknown AI provider %q", s.Provider)
	}
	s.Model = strings.TrimSpace(s.Model)
	if s.Model == "" {
		s.Model = DefaultModels[s.Provider]
	}
	if s.Model == "" {
		return fmt.Errorf("choose a model for %s (use \"Load models\" to see the list)", s.Provider)
	}
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if s.BaseURL == "" {
		s.BaseURL = DefaultBaseURLs[s.Provider]
	}
	if s.BaseURL != "" {
		u, err := url.Parse(s.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("base URL must look like https://host/path")
		}
		// Cloud providers must use HTTPS so the API key is never sent in clear text.
		// Plain HTTP is only allowed for local models.
		if u.Scheme == "http" && s.Provider != ProviderLocal {
			return fmt.Errorf("%s must use an https:// address", s.Provider)
		}
	}
	if s.Provider != ProviderLocal && s.APIKey == "" {
		return fmt.Errorf("%s needs an API key", s.Provider)
	}
	if s.Effort == "" {
		s.Effort = "high"
	}
	if !contains(EffortLevels, s.Effort) {
		return fmt.Errorf("effort must be one of %s", strings.Join(EffortLevels, ", "))
	}
	return nil
}

// New builds the Provider described by the settings. Call Validate first.
func New(s Settings, httpClient *http.Client) (Provider, error) {
	if httpClient == nil {
		// Long timeout: one model step can take a few minutes on hard problems.
		httpClient = &http.Client{Timeout: 10 * time.Minute}
	}
	switch s.Provider {
	case ProviderAnthropic:
		return newAnthropic(s, httpClient), nil
	case ProviderGemini:
		return &gemini{settings: s, http: httpClient}, nil
	case ProviderXAI, ProviderOpenAI, ProviderLocal:
		return &openAICompat{settings: s, http: httpClient}, nil
	}
	return nil, fmt.Errorf("unknown AI provider %q", s.Provider)
}

// contains reports whether list holds v.
func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
