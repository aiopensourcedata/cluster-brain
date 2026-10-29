package ai

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const AnthropicOrigin = "https://api.anthropic.com"

type anthropicProvider struct {
	sdk       anthropic.Client
	http      *http.Client
	transport *http.Transport
	model     string
}

type anthropicTransport struct {
	base http.RoundTripper
	key  string
}

func (t anthropicTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	allowed := r.Method == "POST" && r.URL.Path == "/v1/messages" && r.URL.RawQuery == "" || r.Method == "GET" && r.URL.Path == "/v1/models" && (r.URL.RawQuery == "" || r.URL.RawQuery == "limit=100")
	if r.URL.Scheme+"://"+r.URL.Host != AnthropicOrigin || r.URL.User != nil || r.URL.Fragment != "" || r.URL.RawPath != "" || r.URL.ForceQuery || !allowed {
		return nil, errors.New("Anthropic request blocked")
	}
	r = r.Clone(r.Context())
	r.Host = ""
	r.Header = http.Header{}
	r.Header.Set("x-api-key", t.key)
	r.Header.Set("anthropic-version", "2023-06-01")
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
		resp.Body.Close()
		return nil, &directHTTPError{provider: "Anthropic", status: resp.StatusCode}
	}
	resp.Body = boundedBody{Reader: http.MaxBytesReader(nil, resp.Body, 512<<10), Closer: resp.Body}
	return resp, nil
}
func NewAnthropic(s Settings, key string) (Provider, error) {
	if s.Endpoint != AnthropicOrigin || s.Provider != "anthropic" {
		return nil, errors.New("Anthropic requires its fixed HTTPS origin")
	}
	if !s.AllowPaidModels {
		return nil, errors.New("Anthropic requires explicit paid-model consent")
	}
	if strings.TrimSpace(key) == "" || len(key) > 4096 || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("an explicit valid Anthropic API key is required")
	}
	t := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 120 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second}
	h := &http.Client{Transport: anthropicTransport{base: t, key: key}, Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sdk := anthropic.NewClient(option.WithAPIKey(key), option.WithBaseURL(AnthropicOrigin), option.WithHTTPClient(h), option.WithMaxRetries(0))
	return &anthropicProvider{sdk: sdk, http: h, transport: t, model: s.Model}, nil
}
func (p *anthropicProvider) Close() { p.transport.CloseIdleConnections() }
func anthropicError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var status *directHTTPError
	if errors.As(err, &status) {
		return status
	}
	return errors.New("Anthropic request failed; check credentials, model compatibility and provider availability")
}
func (p *anthropicProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	if g.MaxTokens < 1 || g.MaxTokens > 16384 {
		return errors.New("invalid generation token bound")
	}
	request := anthropic.MessageNewParams{Model: anthropic.Model(p.model), MaxTokens: int64(g.MaxTokens)}
	for _, m := range g.Messages {
		switch m.Role {
		case "system":
			request.System = append(request.System, anthropic.TextBlockParam{Text: m.Content})
		case "user":
			request.Messages = append(request.Messages, anthropic.NewUserMessage(anthropic.NewTextBlock(m.Content)))
		case "assistant":
			request.Messages = append(request.Messages, anthropic.NewAssistantMessage(anthropic.NewTextBlock(m.Content)))
		default:
			return errors.New("unsupported message role")
		}
	}
	if g.JSON {
		request.System = append(request.System, anthropic.TextBlockParam{Text: "Return only a JSON object, without markdown fences. Follow the supplied answer schema."})
	}
	stream := p.sdk.Messages.NewStreaming(ctx, request)
	defer stream.Close()
	stopped, ended := false, false
	var input, cacheRead, cacheCreate int64
	haveInput := false
	for stream.Next() {
		e := stream.Current()
		switch e.Type {
		case "message_start":
			u := e.Message.Usage
			input, cacheRead, cacheCreate = u.InputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens
			haveInput = u.JSON.InputTokens.Valid()
			if g.ReportMetadata != nil {
				m := ProviderMetadata{Model: string(e.Message.Model)}
				if haveInput {
					total := input + cacheRead + cacheCreate
					m.InputTokens = &total
				}
				g.ReportMetadata(m)
			}
		case "content_block_start":
			switch e.ContentBlock.Type {
			case "text", "thinking", "redacted_thinking":
			default:
				return finishProblem("tool_calls")
			}
		case "content_block_delta":
			switch e.Delta.Type {
			case "text_delta":
				if err := emit(e.Delta.Text); err != nil {
					return err
				}
			case "thinking_delta", "signature_delta":
			default:
				return finishProblem("tool_calls")
			}
		case "message_delta":
			if g.ReportMetadata != nil {
				u := e.Usage
				m := ProviderMetadata{}
				if u.JSON.InputTokens.Valid() {
					input = u.InputTokens
					haveInput = true
				}
				if u.JSON.CacheReadInputTokens.Valid() {
					cacheRead = u.CacheReadInputTokens
				}
				if u.JSON.CacheCreationInputTokens.Valid() {
					cacheCreate = u.CacheCreationInputTokens
				}
				if haveInput {
					total := input + cacheRead + cacheCreate
					m.InputTokens = &total
				}
				if u.JSON.OutputTokens.Valid() {
					m.OutputTokens = &u.OutputTokens
				}
				g.ReportMetadata(m)
			}
			switch string(e.Delta.StopReason) {
			case "end_turn", "stop_sequence":
				ended = true
			case "max_tokens", "model_context_window_exceeded":
				return finishProblem("length")
			case "tool_use":
				return finishProblem("tool_calls")
			case "refusal":
				return finishProblem("content_filter")
			case "":
			default:
				return finishProblem("")
			}
		case "message_stop":
			stopped = true
		case "content_block_stop":
		default:
			return errors.New("Anthropic returned an unsupported stream event")
		}
	}
	if err := stream.Err(); err != nil {
		return anthropicError(ctx, err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !stopped || !ended {
		return finishProblem("")
	}
	return nil
}
func (p *anthropicProvider) Models(ctx context.Context) ([]string, error) {
	page, err := p.sdk.Models.List(ctx, anthropic.ModelListParams{Limit: anthropic.Int(100)})
	if err != nil {
		return nil, anthropicError(ctx, err)
	}
	ids := []string{}
	for _, m := range page.Data {
		if len(ids) >= 100 {
			break
		}
		if strings.HasPrefix(m.ID, "claude-") && len(m.ID) <= 200 && !strings.ContainsAny(m.ID, "\r\n") {
			ids = append(ids, m.ID)
		}
	}
	sort.Strings(ids)
	return ids, nil
}
