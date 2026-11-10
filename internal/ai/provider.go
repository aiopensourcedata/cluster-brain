package ai

import (
	"context"
	"errors"
)

// Provider isolates orchestration from vendor SDKs. Stream must honor ctx and
// propagate callback errors, including output bounds and disconnected clients.
type Provider interface {
	Stream(context.Context, Generation, func(string) error) error
	Models(context.Context) ([]string, error)
	Close()
}
type Generation struct {
	// Called synchronously by supported adapters when accounting data arrives.
	ReportMetadata func(ProviderMetadata)
	Messages       []Message
	MaxTokens      int
	JSON           bool
}
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Factory func(Settings, string) (Provider, error)

func NewProvider(s Settings, key string) (Provider, error) {
	if s.Provider == "openai" || s.Provider == "deepseek" || s.Provider == "gemini" || s.Provider == "glm" || s.Provider == "local" {
		return NewDirect(s, key)
	}
	if s.Provider == "anthropic" {
		return NewAnthropic(s, key)
	}
	if s.Provider == "openrouter" {
		return NewOpenRouter(s, key)
	}
	if s.Provider == "ollama" {
		return NewOllama(s, key)
	}
	return nil, errors.New("unsupported AI provider")
}

type Model struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Free          bool   `json:"free"`
	ContextLength int    `json:"contextLength,omitempty"`
}

// RequiresPaidConsent applies even when an account may offer a limited free tier.
func RequiresPaidConsent(provider string) bool {
	return provider == "openai" || provider == "deepseek" || provider == "gemini" || provider == "anthropic" || provider == "glm"
}
