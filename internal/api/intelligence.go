package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func decode(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	typeName, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typeName != "application/json" {
		fail(w, 415, "invalid_content_type", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 24<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		fail(w, 400, "invalid_body", "Invalid or oversized JSON request")
		return false
	}
	var extra interface{}
	if decoder.Decode(&extra) != io.EOF {
		fail(w, 400, "invalid_body", "Only one JSON object is supported")
		return false
	}
	return true
}
func (s *Server) intelligence(w http.ResponseWriter, r *http.Request) bool {
	principal := policy.Operator() // Handler has already authenticated the installation token.
	switch r.URL.Path {
	case "/api/v1/logs":
		if r.Method != "GET" {
			fail(w, 405, "read_only", "Use GET to retrieve bounded logs")
			return true
		}
		if s.Tools == nil || !s.Tools.LogsEnabled {
			fail(w, 403, "logs_disabled", "Pod log access is disabled by this installation")
			return true
		}
		q := r.URL.Query()
		lines := 100
		var err error
		if q.Has("lines") {
			lines, err = strconv.Atoi(q.Get("lines"))
			if err != nil {
				fail(w, 400, "invalid_parameter", "lines must be 1–500")
				return true
			}
		}
		previous := false
		if q.Has("previous") {
			previous, err = strconv.ParseBool(q.Get("previous"))
			if err != nil {
				fail(w, 400, "invalid_parameter", "previous must be true or false")
				return true
			}
		}
		result, err := s.Tools.ReadLogs(r.Context(), principal, tools.Target{Kind: "Pod", Namespace: q.Get("namespace"), Name: q.Get("name")}, q.Get("container"), lines, previous)
		if err != nil {
			switch {
			case apierrors.IsForbidden(err) || errors.Is(err, tools.ErrForbidden):
				fail(w, 403, "forbidden", "Kubernetes denied Pod log access")
			case errors.Is(err, tools.ErrNotFound):
				fail(w, 404, "not_found", "Pod is absent from the inventory")
			case apierrors.IsNotFound(err):
				fail(w, 404, "not_found", "Pod or container logs are unavailable")
			default:
				fail(w, 400, "logs_unavailable", "Logs unavailable; verify target, container, bounds and Kubernetes permissions")
			}
			return true
		}
		if s.AI != nil {
			result.Text = s.AI.Redact(result.Text)
		}
		write(w, 200, result)
		return true
	case "/api/v1/ai/config":
		if s.AI == nil {
			fail(w, 503, "ai_unavailable", "AI service is unavailable")
			return true
		}
		switch r.Method {
		case "GET":
			write(w, 200, s.AI.Config())
		case "PUT":
			var input struct {
				Enabled         bool   `json:"enabled"`
				Provider        string `json:"provider"`
				Model           string `json:"model"`
				Endpoint        string `json:"endpoint"`
				APIKey          string `json:"apiKey"`
				ContextTokens   int    `json:"contextTokens"`
				AllowPaidModels bool   `json:"allowPaidModels"`
			}
			if !decode(w, r, &input) {
				return true
			}
			err := s.AI.Configure(principal, ai.Settings{Enabled: input.Enabled, Provider: input.Provider, Model: input.Model, Endpoint: input.Endpoint, ContextTokens: input.ContextTokens, AllowPaidModels: input.AllowPaidModels}, input.APIKey)
			if err != nil {
				fail(w, 400, "invalid_configuration", err.Error())
				return true
			}
			write(w, 200, s.AI.Config())
		default:
			fail(w, 405, "method_not_allowed", "Use GET or PUT for provider configuration")
		}
		return true
	case "/api/v1/ai/models":
		if r.Method != "GET" {
			fail(w, 405, "method_not_allowed", "Use GET to list installed models")
			return true
		}
		if s.AI == nil {
			fail(w, 503, "ai_unavailable", "AI service is unavailable")
			return true
		}
		selected := r.URL.Query().Get("provider")
		if selected != "" && !ai.SupportedProvider(selected) {
			fail(w, 400, "invalid_provider", "supported providers: ollama, local, openrouter, openai, deepseek, gemini, anthropic, glm")
			return true
		}
		models, err := s.AI.Catalog(r.Context(), principal, selected)
		if err != nil {
			fail(w, 502, "provider_unavailable", err.Error())
			return true
		}
		ids := make([]string, 0, len(models))
		for _, model := range models {
			ids = append(ids, model.ID)
		}
		write(w, 200, map[string]interface{}{"items": ids, "models": models})
		return true
	case "/api/v1/ai/scope":
		if r.Method != "GET" {
			fail(w, 405, "method_not_allowed", "Use GET to preview investigation scope")
			return true
		}
		if s.AI == nil {
			fail(w, 503, "ai_unavailable", "AI service is unavailable")
			return true
		}
		target := tools.Target{Kind: r.URL.Query().Get("kind"), Namespace: r.URL.Query().Get("namespace"), Name: r.URL.Query().Get("name")}
		scope, err := s.AI.Preview(principal, target)
		if err != nil {
			status := 400
			if errors.Is(err, tools.ErrNotFound) {
				status = 404
			}
			if errors.Is(err, tools.ErrForbidden) {
				status = 403
			}
			fail(w, status, "scope_unavailable", err.Error())
			return true
		}
		write(w, 200, scope)
		return true
	case "/api/v1/ai/chat":
		if r.Method != "POST" {
			fail(w, 405, "method_not_allowed", "Use POST to start an investigation")
			return true
		}
		if s.AI == nil {
			fail(w, 503, "ai_unavailable", "AI service is unavailable")
			return true
		}
		var input ai.Investigation
		if !decode(w, r, &input) {
			return true
		}
		if err := s.AI.Validate(principal, input); err != nil {
			status := 400
			if errors.Is(err, ai.ErrDisabled) {
				status = 503
			}
			if errors.Is(err, tools.ErrScopeChanged) {
				status = 409
			}
			if errors.Is(err, tools.ErrNotFound) {
				status = 404
			}
			fail(w, status, "investigation_unavailable", err.Error())
			return true
		}
		// Override the normal REST write deadline only for this bounded, cancellable stream.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(s.AI.Deadline() + 5*time.Second))
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		flusher, ok := w.(http.Flusher)
		if !ok {
			fail(w, 500, "stream_unavailable", "Streaming is unavailable")
			return true
		}
		emit := func(event string, data interface{}) error {
			b, err := json.Marshal(data)
			if err != nil {
				return err
			}
			if _, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
				return err
			}
			flusher.Flush()
			return r.Context().Err()
		}
		if err := s.AI.Investigate(r.Context(), principal, input, emit); err != nil && r.Context().Err() == nil {
			_ = emit("error", map[string]interface{}{"message": s.AI.Redact(err.Error()), "finishedAt": time.Now().UTC()})
		}
		return true
	}
	return false
}
