package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"time"

	ollama "github.com/ollama/ollama/api"
	"github.com/ollama/ollama/envconfig"
)

type ollamaProvider struct {
	client        *ollama.Client
	model         string
	transport     *http.Transport
	contextTokens int
}

// guardedTransport restricts the SDK to two read/inference paths and one origin.
// It never uses ambient Ollama credentials, HTTP proxy environment, or redirects.
type guardedTransport struct {
	base   http.RoundTripper
	origin string
	key    string
}
type boundedBody struct {
	io.Reader
	io.Closer
}

func (t guardedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != t.origin || r.URL.RawQuery != "" || !((r.Method == "POST" && r.URL.Path == "/api/chat") || (r.Method == "GET" && r.URL.Path == "/api/tags")) {
		return nil, errors.New("provider request blocked")
	}
	r = r.Clone(r.Context())
	r.Header = r.Header.Clone()
	r.Header.Del("Authorization")
	if t.key != "" {
		r.Header.Set("Authorization", "Bearer "+t.key)
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		code, detail := httpFailure(resp.StatusCode)
		return nil, &responseFailure{code: code, details: detail}
	}
	resp.Body = boundedBody{Reader: io.LimitReader(resp.Body, 512<<10), Closer: resp.Body}
	return resp, nil
}
func NewOllama(s Settings, key string) (Provider, error) {
	// The SDK can otherwise sign requests with a user's ambient ~/.ollama key.
	if envconfig.UseAuth() {
		return nil, errors.New("ambient OLLAMA_AUTH must be disabled; configure a provider key explicitly")
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Hostname() == "ollama.com" {
		return nil, errors.New("only an approved Ollama server origin is supported")
	}
	t := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 120 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second}
	h := &http.Client{Transport: guardedTransport{base: t, origin: s.Endpoint, key: key}, Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	contextTokens := s.ContextTokens
	if contextTokens == 0 {
		contextTokens = 4096
	}
	return &ollamaProvider{client: ollama.NewClient(u, h), model: s.Model, transport: t, contextTokens: contextTokens}, nil
}
func (p *ollamaProvider) Close() { p.transport.CloseIdleConnections() }
func (p *ollamaProvider) Stream(ctx context.Context, request Generation, emit func(string) error) error {
	ms := make([]ollama.Message, 0, len(request.Messages))
	for _, m := range request.Messages {
		ms = append(ms, ollama.Message{Role: m.Role, Content: m.Content})
	}
	stream := true
	done := false
	doneReason := ""
	toolCalls := false
	var format json.RawMessage
	if request.JSON {
		format = json.RawMessage(`"json"`)
	}
	err := p.client.Chat(ctx, &ollama.ChatRequest{Model: p.model, Messages: ms, Stream: &stream, Format: format, Think: &ollama.ThinkValue{Value: false}, Options: map[string]interface{}{"num_predict": request.MaxTokens, "num_ctx": p.contextTokens, "temperature": 0}}, func(r ollama.ChatResponse) error {
		done = r.Done
		if len(r.Message.ToolCalls) > 0 {
			toolCalls = true
		}
		if r.Done {
			doneReason = r.DoneReason
		}
		if request.ReportMetadata != nil {
			m := ProviderMetadata{Model: r.Model}
			if r.Done {
				input, output := int64(r.PromptEvalCount), int64(r.EvalCount)
				if input > 0 {
					m.InputTokens = &input
				}
				if output > 0 {
					m.OutputTokens = &output
				}
			}
			request.ReportMetadata(m)
		}
		return emit(r.Message.Content)
	})
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var failure *responseFailure
		if errors.As(err, &failure) {
			return failure
		}
		return errors.New("Ollama request failed; check the endpoint, model availability and credentials")
	}
	if toolCalls {
		return finishProblem("tool_calls")
	}
	if doneReason == "length" {
		return finishProblem("length")
	}
	if !done {
		return errors.New("Ollama stream ended before completion")
	}
	if doneReason != "" && doneReason != "stop" {
		return finishProblem(doneReason)
	}
	return nil
}
func (p *ollamaProvider) Models(ctx context.Context) ([]string, error) {
	r, err := p.client.List(ctx)
	if err != nil {
		return nil, errors.New("Ollama models unavailable; check the configured API endpoint")
	}
	out := []string{}
	for _, m := range r.Models {
		if len(out) >= 100 {
			break
		}
		out = append(out, m.Name)
	}
	sort.Strings(out)
	return out, nil
}
