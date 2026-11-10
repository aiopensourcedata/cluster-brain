package ai

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
)

const OpenAIOrigin = "https://api.openai.com"
const DeepSeekOrigin = "https://api.deepseek.com"
const GeminiOrigin = "https://generativelanguage.googleapis.com"
const GLMOrigin = "https://api.z.ai"
const LocalOrigin = "http://127.0.0.1:8000"

func SupportedProvider(provider string) bool {
	return provider == "ollama" || provider == "openrouter" || provider == "openai" || provider == "deepseek" || provider == "gemini" || provider == "anthropic" || provider == "glm" || provider == "local"
}

func DefaultEndpoint(provider string) string {
	switch provider {
	case "ollama":
		return "http://127.0.0.1:11434"
	case "openrouter":
		return OpenRouterOrigin
	case "openai":
		return OpenAIOrigin
	case "glm":
		return GLMOrigin
	case "anthropic":
		return AnthropicOrigin
	case "gemini":
		return GeminiOrigin
	case "deepseek":
		return DeepSeekOrigin
	case "local":
		return LocalOrigin
	}
	return ""
}

func DefaultModel(provider string) string {
	switch provider {
	case "openrouter":
		return "openrouter/free"
	case "openai":
		return "gpt-5.4-mini"
	case "glm":
		return "glm-5.3"
	case "anthropic":
		return "claude-haiku-5-5"
	case "gemini":
		return "gemini-3.8-flash"
	case "deepseek":
		return "deepseek-flash"
	}
	return ""
}

type directProvider struct {
	sdk       openai.Client
	http      *http.Client
	transport *http.Transport
	settings  Settings
}

type directHTTPError struct {
	provider string
	status   int
}

func (e *directHTTPError) Error() string {
	switch e.status {
	case 401, 403:
		return e.provider + " authentication failed; check the API key and account permissions"
	case 402:
		return e.provider + " account balance prevents this request"
	case 429:
		return e.provider + " rate or usage limit reached; check your account quota"
	case 404:
		return e.provider + " model or API is unavailable; check the selected model"
	case 400, 422:
		return e.provider + " rejected the request; check model compatibility and token limits"
	default:
		return e.provider + " request failed; check provider availability"
	}
}

type directTransport struct {
	base                          http.RoundTripper
	origin, prefix, key, provider string
}

func (t directTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != t.origin || r.URL.User != nil || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" || r.URL.RawPath != "" || !((r.Method == "POST" && r.URL.Path == t.prefix+"/chat/completions") || (r.Method == "GET" && r.URL.Path == t.prefix+"/models")) {
		return nil, errors.New("direct provider request blocked")
	}
	r = r.Clone(r.Context())
	r.Host = ""
	// SDK defaults may read OPENAI_* environment headers, keys and project IDs.
	// Forward only explicit application headers/credentials to either provider.
	r.Header = http.Header{}
	r.Header.Set("Authorization", "Bearer "+t.key)
	r.Header.Set("User-Agent", "cluster-brain")
	r.Header.Set("Accept", "application/json")
	if r.Method == "POST" {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "text/event-stream")
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, &directHTTPError{provider: t.provider, status: resp.StatusCode}
	}
	resp.Body = boundedBody{Reader: http.MaxBytesReader(nil, resp.Body, 512<<10), Closer: resp.Body}
	return resp, nil
}

func NewDirect(s Settings, key string) (Provider, error) {
	if s.Provider == "local" {
		if strings.TrimSpace(s.Endpoint) == "" {
			return nil, errors.New("local provider requires an explicit origin")
		}
		// Many local OpenAI-compatible servers ignore the key but the SDK
		// expects a non-empty value. Keep a non-secret placeholder.
		if strings.TrimSpace(key) == "" {
			key = "local"
		}
		if len(key) > 4096 || strings.ContainsAny(key, "\r\n") {
			return nil, errors.New("invalid local provider credential")
		}
	} else {
		if s.Provider != "openai" && s.Provider != "deepseek" && s.Provider != "gemini" && s.Provider != "glm" || s.Endpoint != DefaultEndpoint(s.Provider) {
			return nil, errors.New("direct providers require their fixed HTTPS origin")
		}
		if strings.TrimSpace(key) == "" || len(key) > 4096 || strings.ContainsAny(key, "\r\n") {
			return nil, errors.New("an explicit valid provider API key is required")
		}
		if !s.AllowPaidModels {
			return nil, errors.New("direct inference requires explicit paid-model consent")
		}
	}
	prefix := directPrefix(s.Provider)
	t := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 120 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second}
	// The context deadline is the authoritative bound; the client timeout is a
	// backstop for local engines that can legitimately generate for minutes.
	h := &http.Client{Transport: directTransport{base: t, origin: s.Endpoint, prefix: prefix, key: key, provider: s.Provider}, Timeout: time.Hour, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sdk := openai.NewClient(option.WithAPIKey(key), option.WithBaseURL(s.Endpoint+prefix+"/"), option.WithHTTPClient(h), option.WithMaxRetries(0), option.WithOrganization(""), option.WithProject(""))
	return &directProvider{sdk: sdk, http: h, transport: t, settings: s}, nil
}

func (p *directProvider) Close() { p.transport.CloseIdleConnections() }
func (p *directProvider) safeError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var status *directHTTPError
	if errors.As(err, &status) {
		return status
	}
	return errors.New(p.settings.Provider + " request failed; check credentials, model compatibility and provider availability")
}

func (p *directProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	if g.MaxTokens < 1 || g.MaxTokens > 16384 {
		return errors.New("invalid generation token bound")
	}
	messages := make([]openai.ChatCompletionMessageParamUnion, 0, len(g.Messages))
	for _, m := range g.Messages {
		switch m.Role {
		case "system":
			messages = append(messages, openai.SystemMessage(m.Content))
		case "user":
			messages = append(messages, openai.UserMessage(m.Content))
		case "assistant":
			messages = append(messages, openai.AssistantMessage(m.Content))
		default:
			return errors.New("unsupported message role")
		}
	}
	request := openai.ChatCompletionNewParams{Model: p.settings.Model, Messages: messages}
	options := []option.RequestOption{}
	if g.ReportMetadata != nil && p.settings.Provider != "glm" {
		request.StreamOptions = openai.ChatCompletionStreamOptionsParam{IncludeUsage: openai.Bool(true)}
	}
	if p.settings.Provider == "openai" {
		request.MaxCompletionTokens = openai.Int(int64(g.MaxTokens))
		request.Store = openai.Bool(false)
		// These documented GPT families support none. Other models use their
		// own defaults rather than receiving unsupported reasoning parameters.
		if strings.HasPrefix(p.settings.Model, "gpt-5.4") || strings.HasPrefix(p.settings.Model, "gpt-5.5") {
			request.ReasoningEffort = shared.ReasoningEffortNone
		}
	} else {
		request.MaxTokens = openai.Int(int64(g.MaxTokens))
		if p.settings.Provider == "deepseek" {
			options = append(options, option.WithJSONSet("thinking", map[string]string{"type": "disabled"}))
		}
	}
	if p.settings.Provider == "glm" {
		// Current 5.3 models require thinking; keep it bounded without forwarding
		// hidden reasoning. Older documented hybrid models permit disabling it.
		if strings.HasPrefix(p.settings.Model, "glm-5.3") {
			request.ReasoningEffort = shared.ReasoningEffortLow
		} else if p.settings.Model == "glm-5.2" || p.settings.Model == "glm-5.1" || p.settings.Model == "glm-5" || strings.HasPrefix(p.settings.Model, "glm-4.7") || strings.HasPrefix(p.settings.Model, "glm-4.6") {
			options = append(options, option.WithJSONSet("thinking", map[string]string{"type": "disabled"}))
		}
	}
	if g.JSON && p.settings.Provider != "local" {
		request.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONObject: &shared.ResponseFormatJSONObjectParam{}}
	}
	// Local OpenAI-compatible engines may reject response_format grammars. The
	// prompt still requests JSON and the platform validator enforces the schema.
	stream := p.sdk.Chat.Completions.NewStreaming(ctx, request, options...)
	defer stream.Close()
	complete := false
	for stream.Next() {
		chunk := stream.Current()
		if g.ReportMetadata != nil {
			m := ProviderMetadata{Model: chunk.Model}
			if chunk.JSON.Usage.Valid() {
				m.InputTokens = &chunk.Usage.PromptTokens
				m.OutputTokens = &chunk.Usage.CompletionTokens
			}
			g.ReportMetadata(m)
		}
		for _, choice := range chunk.Choices {
			if choice.Index != 0 {
				continue
			}
			if len(choice.Delta.ToolCalls) != 0 || choice.Delta.FunctionCall.Name != "" || choice.Delta.FunctionCall.Arguments != "" {
				return finishProblem("tool_calls")
			}
			if choice.Delta.Refusal != "" {
				return responseProblem("response_filtered", "generation", "Provider declined the request.", "")
			}
			if choice.Delta.Content != "" {
				if err := emit(choice.Delta.Content); err != nil {
					return err
				}
			}
			if choice.FinishReason != "" {
				if choice.FinishReason != "stop" {
					reason := choice.FinishReason
					if p.settings.Provider == "glm" {
						if reason == "sensitive" {
							reason = "content_filter"
						}
						if reason == "network_error" {
							reason = "aborted"
						}
					}
					return finishProblem(reason)
				}
				complete = true
			}
		}
	}
	if err := stream.Err(); err != nil {
		return p.safeError(ctx, err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !complete {
		return finishProblem("")
	}
	return nil
}

func (p *directProvider) Models(ctx context.Context) ([]string, error) {
	if p.settings.Provider == "glm" {
		return nil, errors.New("Z.ai model discovery is unavailable; enter a GLM text model ID manually")
	}
	page, err := p.sdk.Models.List(ctx)
	if err != nil {
		return nil, p.safeError(ctx, err)
	}
	ids := []string{}
	for _, m := range page.Data {
		if len(m.ID) > 200 || strings.ContainsAny(m.ID, "\r\n") {
			continue
		}
		// Gemini's OpenAI-compatible catalog may return "models/<id>"; the
		// chat endpoint expects the bare model ID.
		id := strings.TrimPrefix(m.ID, "models/")
		if p.settings.Provider == "local" {
			if id != "" {
				ids = append(ids, id)
			}
			continue
		}
		if p.settings.Provider == "deepseek" && strings.HasPrefix(id, "deepseek-") || p.settings.Provider == "openai" && chatGPTModel(id) || p.settings.Provider == "gemini" && strings.HasPrefix(id, "gemini-") {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) > 100 {
		ids = ids[:100]
	}
	return ids, nil
}

func chatGPTModel(id string) bool {
	if !strings.HasPrefix(id, "gpt-") {
		return false
	}
	for _, unsupported := range []string{"image", "audio", "realtime", "transcribe", "tts", "search", "codex", "instruct"} {
		if strings.Contains(id, unsupported) {
			return false
		}
	}
	return true
}

func directPrefix(provider string) string {
	switch provider {
	case "openai":
		return "/v1"
	case "glm":
		return "/api/paas/v4"
	case "gemini":
		return "/v1beta/openai"
	case "local":
		return "/v1"
	default:
		return ""
	}
}
