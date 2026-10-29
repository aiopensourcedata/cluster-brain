package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	openrouter "github.com/OpenRouterTeam/go-sdk"
	"github.com/OpenRouterTeam/go-sdk/models/components"
	"github.com/OpenRouterTeam/go-sdk/retry"
)

const OpenRouterOrigin = "https://openrouter.ai"

func freeModelID(id string) bool { return id == "openrouter/free" || strings.HasSuffix(id, ":free") }

type openRouterProvider struct {
	sdk       *openrouter.OpenRouter
	http      *http.Client
	transport *http.Transport
	settings  Settings
	key       string
}

type providerHTTPError struct{ status int }

func (e *providerHTTPError) Error() string {
	switch e.status {
	case 401, 403:
		return "OpenRouter authentication failed; check the API key and account permissions"
	case 402:
		return "OpenRouter account balance or usage limit prevents this request"
	case 429:
		return "OpenRouter rate limit reached; free models have limited availability, try again later"
	case 404:
		return "OpenRouter model is unavailable; refresh the model catalog"
	default:
		return "OpenRouter request failed; check provider availability and model settings"
	}
}

type openRouterTransport struct {
	base http.RoundTripper
	key  string
}

func (t openRouterTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != OpenRouterOrigin || r.URL.RawQuery != "" || r.URL.User != nil || !((r.Method == "GET" && r.URL.Path == "/api/v1/models") || (r.Method == "POST" && r.URL.Path == "/api/v1/chat/completions")) {
		return nil, errors.New("OpenRouter request blocked")
	}
	r = r.Clone(r.Context())
	r.Header = r.Header.Clone()
	r.Header.Del("Authorization")
	// The public catalog does not need credentials.
	if r.Method == "POST" {
		if t.key == "" {
			return nil, errors.New("an OpenRouter API key is required")
		}
		r.Header.Set("Authorization", "Bearer "+t.key)
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, &providerHTTPError{status: resp.StatusCode}
	}
	limit := int64(512 << 10)
	if r.Method == "GET" {
		limit = 2 << 20
	}
	resp.Body = boundedBody{Reader: io.LimitReader(resp.Body, limit), Closer: resp.Body}
	return resp, nil
}

func NewOpenRouter(s Settings, key string) (Provider, error) {
	if s.Endpoint != OpenRouterOrigin {
		return nil, errors.New("OpenRouter requires https://openrouter.ai")
	}
	t := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 30 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second}
	h := &http.Client{Transport: openRouterTransport{base: t, key: key}, Timeout: 120 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &openRouterProvider{sdk: openrouter.New(openrouter.WithServerURL(OpenRouterOrigin+"/api/v1"), openrouter.WithClient(h), openrouter.WithSecurity(key), openrouter.WithRetryConfig(retry.Config{Strategy: "none"})), http: h, transport: t, settings: s, key: key}, nil
}
func (p *openRouterProvider) Close() { p.transport.CloseIdleConnections() }
func openRouterError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var status *providerHTTPError
	if errors.As(err, &status) {
		return status
	}
	// SDK errors can contain upstream bodies; never return those to callers.
	return errors.New("OpenRouter request failed; check the API key, model availability and provider status")
}
func (p *openRouterProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	if strings.TrimSpace(p.key) == "" {
		return errors.New("an OpenRouter API key is required")
	}
	if !p.settings.AllowPaidModels && !freeModelID(p.settings.Model) {
		return errors.New("paid OpenRouter models are disabled")
	}
	routing := map[string]any{"data_collection": "deny"}
	if !p.settings.AllowPaidModels {
		routing["max_price"] = map[string]string{"prompt": "0", "completion": "0", "request": "0"}
	}
	body := map[string]any{"model": p.settings.Model, "messages": g.Messages, "stream": true, "max_tokens": g.MaxTokens, "temperature": 0, "provider": routing}
	if g.ReportMetadata != nil {
		body["stream_options"] = map[string]bool{"include_usage": true}
	}
	if g.JSON {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	// Convert our small, vendor-independent request into the SDK's generated unions.
	raw, err := json.Marshal(body)
	if err != nil {
		return errors.New("invalid OpenRouter request")
	}
	var request components.ChatRequest
	if err = json.Unmarshal(raw, &request); err != nil {
		return errors.New("invalid OpenRouter request")
	}
	result, err := p.sdk.Chat.Send(ctx, request, nil)
	if err != nil {
		return openRouterError(ctx, err)
	}
	if result == nil || result.EventStream == nil {
		return errors.New("OpenRouter did not return a stream")
	}
	stream := result.EventStream
	defer stream.Close()
	complete := false
	for stream.Next() {
		chunk := stream.Value().Data
		if g.ReportMetadata != nil {
			m := ProviderMetadata{Model: chunk.Model}
			raw, _ := json.Marshal(chunk.Usage)
			var usage struct {
				Input  *int64      `json:"prompt_tokens"`
				Output *int64      `json:"completion_tokens"`
				Cost   json.Number `json:"cost"`
			}
			if json.Unmarshal(raw, &usage) == nil {
				m.InputTokens = usage.Input
				m.OutputTokens = usage.Output
				if usage.Cost != "" {
					if f, err := usage.Cost.Float64(); err == nil {
						v := strconv.FormatFloat(f, 'f', -1, 64)
						m.CostUSD = &v
					}
				}
			}
			g.ReportMetadata(m)
		}
		if chunk.Error != nil {
			return &providerHTTPError{status: chunk.Error.Code}
		}
		for _, choice := range chunk.Choices {
			if choice.Index != 0 {
				continue
			}
			if len(choice.Delta.ToolCalls) > 0 {
				return errors.New("OpenRouter returned an unauthorized tool call")
			}
			if text, ok := choice.Delta.Content.Get(); ok && text != nil {
				if err := emit(*text); err != nil {
					return err
				}
			}
			if choice.FinishReason != nil {
				switch string(*choice.FinishReason) {
				case "stop":
					complete = true
				case "length":
					return errors.New("OpenRouter response reached its token limit; try a shorter question or another model")
				default:
					return errors.New("OpenRouter could not complete the response")
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return openRouterError(ctx, err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !complete {
		return errors.New("OpenRouter stream ended before completion")
	}
	return nil
}
func (p *openRouterProvider) Models(ctx context.Context) ([]string, error) {
	catalog, err := p.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(catalog))
	for _, m := range catalog {
		ids = append(ids, m.ID)
	}
	return ids, nil
}
func (p *openRouterProvider) Catalog(ctx context.Context) ([]Model, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, OpenRouterOrigin+"/api/v1/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return nil, openRouterError(ctx, err)
	}
	defer resp.Body.Close()
	var catalog struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
			Architecture  struct {
				OutputModalities []string `json:"output_modalities"`
			} `json:"architecture"`
			Pricing map[string]json.RawMessage `json:"pricing"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&catalog); err != nil {
		return nil, errors.New("OpenRouter model catalog is unavailable or exceeds its size limit")
	}
	out := []Model{}
	for _, m := range catalog.Data {
		text := false
		for _, modality := range m.Architecture.OutputModalities {
			text = text || modality == "text"
		}
		if !text || len(m.ID) == 0 || len(m.ID) > 200 || strings.ContainsAny(m.ID, "\r\n") {
			continue
		}
		free := freeModelID(m.ID) && zeroJSONPrice(m.Pricing["prompt"]) && zeroJSONPrice(m.Pricing["completion"])
		for _, price := range m.Pricing {
			free = free && zeroJSONPrice(price)
		}
		out = append(out, Model{ID: m.ID, Name: m.Name, Free: free, ContextLength: m.ContextLength})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Free != out[j].Free {
			return out[i].Free
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > 500 {
		out = out[:500]
	}
	return out, nil
}
func zeroPrice(value string) bool { n, ok := new(big.Rat).SetString(value); return ok && n.Sign() == 0 }

// Pricing may contain structured overrides as well as scalar prices. Unknown
// pricing components must not be advertised as free.
func zeroJSONPrice(raw json.RawMessage) bool {
	var value string
	return json.Unmarshal(raw, &value) == nil && zeroPrice(value)
}
