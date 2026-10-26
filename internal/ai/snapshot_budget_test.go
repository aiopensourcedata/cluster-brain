package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
)

func TestExplicitSnapshotBudgetReachesDeepSeekAndPreservesInput(t *testing.T) {
	calls := 0
	p := directFixture(t, "deepseek", func(r *http.Request) (*http.Response, error) {
		calls++
		var body struct {
			MaxTokens int `json:"max_tokens"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Fatal("invalid request")
		}
		switch body.MaxTokens {
		case 1024:
			return providerResponse(200, "text/event-stream", chunk(`{"partial":`, "length")), nil
		case 4096:
			return providerResponse(200, "text/event-stream", chunk(snapshotAnswer(), "stop")+"data: [DONE]\n\n"), nil
		default:
			t.Fatal("wrong provider token budget", body.MaxTokens)
			return nil, nil
		}
	})
	cfg := Settings{Provider: "deepseek", Endpoint: DeepSeekOrigin, Model: DefaultModel("deepseek"), AllowPaidModels: true, ContextTokens: 16384}
	factory := func(Settings, string) (Provider, error) { return p, nil }
	b := snapshotFixture()
	first, err := diagnoseSnapshot(context.Background(), b, cfg, "explicit-provider-key", true, factory, SnapshotOptions{})
	if err == nil || first.Failure != "response_token_limit" || first.Diagnosis != nil || first.MaxOutputTokens != 1024 || calls != 1 {
		t.Fatal(first, err, calls)
	}
	// Reuse the identical source, including original capture timestamps. A retry
	// is an explicit caller decision, never an automatic provider fallback.
	second, err := diagnoseSnapshot(context.Background(), b, cfg, "explicit-provider-key", true, factory, SnapshotOptions{MaxOutputTokens: 4096})
	if err != nil || second.Outcome != "complete" || second.Diagnosis == nil || second.MaxOutputTokens != 4096 || calls != 2 {
		t.Fatal(second, err, calls)
	}
	if first.InputSHA256 != second.InputSHA256 || first.SourceSHA256 != second.SourceSHA256 || first.PromptVersion != second.PromptVersion {
		t.Fatal("changing output budget changed evidence or prompt")
	}
}

func TestSnapshotOutputBudgetValidationPrecedesProviderCalls(t *testing.T) {
	for _, tokens := range []int{-1, 1, 255, 4097, 1000000} {
		called := false
		result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), snapshotSettings(), "", true, func(Settings, string) (Provider, error) { called = true; return nil, nil }, SnapshotOptions{MaxOutputTokens: tokens})
		if err == nil || called || result.SchemaVersion != "" {
			t.Fatal(tokens, result, err, called)
		}
	}
}

func TestLargerSnapshotOutputBudgetStillEnforcesByteLimit(t *testing.T) {
	p := &snapshotProvider{raw: strings.Repeat("x", diagnosis.MaxBytes+1)}
	result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), snapshotSettings(), "", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{MaxOutputTokens: 4096})
	if err == nil || result.Failure != "response_size_limit" || result.Diagnosis != nil || result.MaxOutputTokens != 4096 || p.request.MaxTokens != 4096 || !p.closed {
		t.Fatal(result, err)
	}
}

func TestLargerOutputReservesContextWithoutDroppingEvidence(t *testing.T) {
	b := snapshotFixture()
	b.Evidence[0].Data = json.RawMessage(`{"text":"` + strings.Repeat("x", 24000) + `"}`)
	for _, tokens := range []int{1024, 4096} {
		called := false
		p := &snapshotProvider{raw: snapshotAnswer()}
		result, err := diagnoseSnapshot(context.Background(), b, snapshotSettings(), "", true, func(Settings, string) (Provider, error) { called = true; return p, nil }, SnapshotOptions{MaxOutputTokens: tokens})
		if tokens == 1024 {
			if err != nil || !called || len(result.Input) < 24000 {
				t.Fatal(result, err, called)
			}
		} else if err == nil || called || result.SchemaVersion != "" {
			t.Fatal("larger answer did not reserve context before inference", result, err, called)
		}
	}
}
