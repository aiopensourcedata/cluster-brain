package ai

import "context"

// Provider isolates orchestration from vendor SDKs. Stream must honor ctx and
// propagate callback errors, including output bounds and disconnected clients.
type Provider interface {
	Stream(context.Context, Generation, func(string) error) error
	Models(context.Context) ([]string, error)
	Close()
}
type Generation struct {
	Messages  []Message
	MaxTokens int
	JSON      bool
}
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Factory func(Settings, string) (Provider, error)
