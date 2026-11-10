package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

// EvaluationCondition selects local comparison controls, not an HTTP authorization mode.
// Every condition uses the same scope validation, registry and retrieval budget.
type EvaluationCondition string

const (
	EvaluationLive          EvaluationCondition = "bounded-live"
	EvaluationFixed         EvaluationCondition = "fixed-tools-model"
	EvaluationDeterministic EvaluationCondition = "deterministic-findings"
)

type EvaluationCall struct {
	Phase           string        `json:"phase"`
	Messages        []Message     `json:"messages"`
	PromptSHA256    string        `json:"promptSha256"`
	MaxTokens       int           `json:"maxTokens"`
	JSON            bool          `json:"json"`
	Measurements    *Measurements `json:"measurements"`
	Output          string        `json:"output"`
	OutputTruncated bool          `json:"outputTruncated"`
	Failed          bool          `json:"failed"`
}

// EvaluateInvestigation runs the actual investigation implementation with a
// prespecified control. Service configuration, authorization and sharing consent
// are still required. No public API flag can select these comparison controls.
// Outputs and prompts are sensitive: the caller must retain them privately.
func (s *Service) EvaluateInvestigation(ctx context.Context, p policy.Principal, r Investigation, condition EvaluationCondition, emit Emit) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if condition != EvaluationLive && condition != EvaluationFixed && condition != EvaluationDeterministic {
		return errors.New("unsupported evaluation condition")
	}
	if r.ResponseFormat != StructuredResponse || len(r.History) > 0 || r.IncludeLogs || !r.IncludeRelated {
		return errors.New("evaluation requires structured answers, approved related scope, no conversation history and no logs")
	}
	// Clone configuration rather than swapping dependencies in a running service.
	cfg, key, configCtx := s.session()
	local := New(s.registry, append([]string{}, s.allowed...), s.known...)
	defer local.Close()
	if !s.Config().Available {
		return ErrDisabled
	}
	if err := local.Configure(p, cfg, key); err != nil {
		return err
	}
	stop := context.AfterFunc(configCtx, local.Close)
	defer stop()
	local.factory = func(cfg Settings, key string) (Provider, error) {
		provider, err := s.factory(cfg, key)
		if err != nil {
			return nil, err
		}
		return &evaluationProvider{Provider: provider, known: append(append([]string{}, s.known...), key), emit: emit}, nil
	}
	err := local.investigate(ctx, p, r, condition, emit)
	if err != nil {
		code, details := describeFailure(err)
		_ = emit("evaluation_failure", struct {
			Code    string         `json:"code"`
			Details FailureDetails `json:"details"`
		}{code, details})
	}
	return err
}

type evaluationProvider struct {
	Provider
	known []string
	emit  Emit
}

func (p *evaluationProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	phase := "interpretation"
	if g.MaxTokens == 128 {
		phase = "planning"
	}
	call := EvaluationCall{Phase: phase, MaxTokens: g.MaxTokens, JSON: g.JSON, Measurements: &Measurements{}, Messages: []Message{}}
	for _, m := range g.Messages {
		m.Content = sanitize.Text(m.Content, p.known...)
		call.Messages = append(call.Messages, m)
	}
	raw, _ := json.Marshal(struct {
		Messages  []Message
		MaxTokens int
		JSON      bool
	}{call.Messages, g.MaxTokens, g.JSON})
	call.PromptSHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	var output strings.Builder
	measured := measuredProvider{Provider: p.Provider, measurement: call.Measurements, known: p.known}
	err := measured.Stream(ctx, g, func(s string) error {
		// Bounded private failure retention, sanitized after chunks are assembled.
		remaining := 32768 - output.Len()
		if len(s) > remaining {
			output.WriteString(s[:remaining])
			call.OutputTruncated = true
		} else {
			output.WriteString(s)
		}
		return emit(s)
	})
	if !call.OutputTruncated {
		call.Output = sanitize.Text(output.String(), p.known...)
	}
	call.Failed = err != nil
	if eventErr := p.emit("evaluation_call", call); err == nil {
		err = eventErr
	}
	return err
}

// Preserve the actual bounded findings returned by the registry, rather than
// reducing this baseline to Pod status and warning-event counts.
func deterministicOutput(items []tools.Evidence) interface{} {
	health := []tools.Evidence{}
	for _, item := range items {
		if item.Tool == "health_findings" {
			health = append(health, item)
		}
	}
	return struct {
		Observations   []Observation    `json:"observations"`
		HealthFindings []tools.Evidence `json:"healthFindings"`
	}{Observations(items), health}
}
