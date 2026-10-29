package ai

import (
	"context"
	"math/big"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
)

// ProviderMetadata contains only accounting fields, never response bodies or credentials.
// Model is the provider-reported identifier, not independent routing verification.
type ProviderMetadata struct {
	Model        string  `json:"model,omitempty"`
	InputTokens  *int64  `json:"inputTokens,omitempty"`
	OutputTokens *int64  `json:"outputTokens,omitempty"`
	CostUSD      *string `json:"costUsd,omitempty"`
}

// Measurements are per-call observations. Nil accounting fields mean unavailable,
// including interrupted streams. Cost is provider-reported, not an invoice total.
type Measurements struct {
	GenerationSeconds   float64  `json:"generationSeconds"`
	FirstContentSeconds *float64 `json:"firstContentSeconds,omitempty"`
	ProviderMetadata
}

func validCost(s string) bool {
	if len(s) == 0 || len(s) > 64 || strings.ContainsAny(s, "/eE+- ") {
		return false
	}
	n, ok := new(big.Rat).SetString(s)
	return ok && n.Sign() >= 0
}

type measuredProvider struct {
	Provider
	measurement *Measurements
	known       []string
}

func (p measuredProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	start := time.Now()
	defer func() { p.measurement.GenerationSeconds = time.Since(start).Seconds() }()
	g.ReportMetadata = func(m ProviderMetadata) {
		if m.Model != "" && len(m.Model) <= 200 {
			p.measurement.Model = sanitize.Text(m.Model, p.known...)
		}
		if m.InputTokens != nil && *m.InputTokens >= 0 {
			v := *m.InputTokens
			p.measurement.InputTokens = &v
		}
		if m.OutputTokens != nil && *m.OutputTokens >= 0 {
			v := *m.OutputTokens
			p.measurement.OutputTokens = &v
		}
		if m.CostUSD != nil && validCost(*m.CostUSD) {
			v := *m.CostUSD
			p.measurement.CostUSD = &v
		}
	}
	return p.Provider.Stream(ctx, g, func(s string) error {
		if s != "" && p.measurement.FirstContentSeconds == nil {
			v := time.Since(start).Seconds()
			p.measurement.FirstContentSeconds = &v
		}
		return emit(s)
	})
}

// Validate rejects malformed accounting instead of treating it as chart data.
func (m *Measurements) Validate() bool {
	if m == nil {
		return true
	}
	if m.GenerationSeconds < 0 || m.GenerationSeconds > 600 || m.GenerationSeconds != m.GenerationSeconds {
		return false
	}
	if m.FirstContentSeconds != nil && (*m.FirstContentSeconds < 0 || *m.FirstContentSeconds > m.GenerationSeconds) {
		return false
	}
	if m.InputTokens != nil && *m.InputTokens < 0 || m.OutputTokens != nil && *m.OutputTokens < 0 {
		return false
	}
	if m.CostUSD != nil && !validCost(*m.CostUSD) {
		return false
	}
	return len(m.Model) <= 200 && sanitize.Text(m.Model) == m.Model
}
