package ai

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

type snapshotProvider struct {
	request              Generation
	raw                  string
	fail                 bool
	closed               bool
	wait                 bool
	deadlineAfter        time.Duration
	entered              chan struct{}
	observedCancellation chan struct{}
}

func (p *snapshotProvider) Close()                                   { p.closed = true }
func (p *snapshotProvider) Models(context.Context) ([]string, error) { return nil, nil }
func (p *snapshotProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	p.request = g
	if p.wait {
		if p.entered != nil {
			close(p.entered)
		}
		if p.deadlineAfter > 0 {
			timer := time.NewTimer(p.deadlineAfter)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return context.DeadlineExceeded
			}
		}
		<-ctx.Done()
		if p.observedCancellation != nil {
			close(p.observedCancellation)
		}
		return ctx.Err()
	}
	if err := emit(p.raw); err != nil {
		return err
	}
	if p.fail {
		return errors.New("private-provider-body provider-private")
	}
	return nil
}

func snapshotFixture() evidence.Bundle {
	now := time.Now().UTC()
	target := tools.Target{Kind: "Pod", Namespace: "team", Name: "app"}
	return evidence.Bundle{
		SchemaVersion: evidence.SchemaVersion,
		Run:           evidence.Run{SchemaVersion: evidence.SchemaVersion, Mode: "evidence-only", ID: "hidden-run-identity", Target: target, StartedAt: now},
		FinishedAt:    now, Outcome: "complete", Scope: json.RawMessage(`{"private":"hidden-scope-annotation"}`),
		Warnings: []string{"hidden-outcome-annotation"},
		Evidence: []tools.Evidence{{ID: "E1", Tool: "resource_status", Target: target, CollectedAt: now, UID: "uid-1", Version: "v1", Data: json.RawMessage(`{"status":"Pending","note":"provider-private","message":"password=hide-me","number":9007199254740993}`)}},
	}
}
func snapshotSettings() Settings {
	return Settings{Provider: "ollama", Model: "test-local", Endpoint: "http://127.0.0.1:11434", ContextTokens: 16384}
}
func snapshotAnswer() string {
	a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Pod Pending provider-private", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"No cause established"}, NextChecks: []diagnosis.NextCheck{}}
	raw, _ := json.Marshal(a)
	return string(raw)
}

func TestSnapshotProjectsOnlyEvidenceAndValidatesInterpretation(t *testing.T) {
	b := snapshotFixture()
	p := &snapshotProvider{raw: snapshotAnswer()}
	result, err := diagnoseSnapshot(context.Background(), b, snapshotSettings(), "provider-private", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{})
	if err != nil || result.Outcome != "complete" || result.Diagnosis == nil || !p.closed || !p.request.JSON || p.request.MaxTokens != 1024 {
		t.Fatal(result, err, p)
	}
	input := string(result.Input)
	request, _ := json.Marshal(p.request)
	for _, private := range []string{"provider-private", "hide-me", "hidden-run-identity", "hidden-scope-annotation", "hidden-outcome-annotation"} {
		encoded, _ := json.Marshal(result)
		if strings.Contains(string(request), private) || strings.Contains(string(encoded), private) {
			t.Fatal("private field escaped projection or redaction", private)
		}
	}
	if !strings.Contains(input, "Pending") || !strings.Contains(input, "9007199254740993") || !strings.Contains(input, "captureFinishedAt") || result.InputSHA256 != fmt.Sprintf("%x", sha256.Sum256(result.Input)) {
		t.Fatal("lost status, capture time or input fingerprint", result)
	}
	if len(result.SourceSHA256) != 64 || result.RoutedModel != "unknown" || result.Strategy != "fixed-context-v1" || result.FinishedAt.Before(result.StartedAt) {
		t.Fatal("incorrect run metadata", result)
	}
	if b.Evidence[0].Data == nil || !strings.Contains(string(b.Evidence[0].Data), "provider-private") || b.Answer != "" || b.Diagnosis != nil {
		t.Fatal("source capture was mutated")
	}
}

func TestSnapshotInputBudgetRejectsImpossibleCombinations(t *testing.T) {
	cases := []struct {
		context, output, want int
		wantErr               bool
	}{
		{2048, 1024, 0, true},
		{2048, 256, 1536, false},
		{4096, 1024, 4096, false},
		{4096, 4096, 0, true},
		{16384, 1024, 28672, false},
		{16384, 4096, 22528, false},
		{1024, 1024, 0, true},
		{16384, 8192, 0, true},
	}
	for _, tc := range cases {
		got, err := snapshotInputBudget(tc.context, tc.output)
		if (err != nil) != tc.wantErr {
			t.Fatalf("context=%d output=%d: unexpected error state: %v", tc.context, tc.output, err)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("context=%d output=%d: got %d, want %d", tc.context, tc.output, got, tc.want)
		}
	}
}

func TestSnapshotRejectsInputsBeforeProviderCreation(t *testing.T) {
	for _, name := range []string{"no consent", "investigation", "failed capture", "empty", "logs consent", "log tool", "secret", "budget", "context too small", "cloud alias", "paid model", "key missing", "remote HTTP"} {
		t.Run(name, func(t *testing.T) {
			b, cfg, share := snapshotFixture(), snapshotSettings(), true
			switch name {
			case "no consent":
				share = false
			case "investigation":
				b.Run.Mode = "investigation"
			case "failed capture":
				b.Outcome, b.Failure = "failed", "canceled"
			case "empty":
				b.Evidence = nil
			case "logs consent":
				b.Run.IncludeLogs = true
			case "log tool":
				b.Evidence[0].Tool = "logs"
			case "secret":
				b.Evidence[0].Target.Kind = "Secret"
			case "budget":
				b.Evidence[0].Data = json.RawMessage(`{"text":"` + strings.Repeat("x", 33000) + `"}`)
			case "context too small":
				cfg.ContextTokens = 2048
			case "cloud alias":
				cfg.Model = "test:cloud"
			case "paid model":
				cfg.Provider, cfg.Model, cfg.Endpoint = "openrouter", "paid/model", OpenRouterOrigin
			case "key missing":
				cfg.Provider, cfg.Model, cfg.Endpoint = "openrouter", "openrouter/free", OpenRouterOrigin
			case "remote HTTP":
				cfg.Endpoint = "http://example.invalid"
			}
			called := false
			result, err := diagnoseSnapshot(context.Background(), b, cfg, "", share, func(Settings, string) (Provider, error) { called = true; return nil, nil }, SnapshotOptions{})
			if err == nil || called || result.SchemaVersion != "" {
				t.Fatal("invalid input reached provider", result, err, called)
			}
		})
	}
}

func TestSnapshotFailuresNeverSavePartialOrInvalidModelOutput(t *testing.T) {
	for _, name := range []string{"malformed", "unknown citation", "oversized", "provider error", "provider construction", "deadline"} {
		t.Run(name, func(t *testing.T) {
			p := &snapshotProvider{raw: snapshotAnswer()}
			ctx := context.Background()
			switch name {
			case "malformed":
				p.raw = "private-provider-body"
			case "unknown citation":
				p.raw = strings.Replace(p.raw, "E1", "E999", 1)
			case "oversized":
				p.raw = strings.Repeat("x", diagnosis.MaxBytes+1)
			case "provider error":
				p.fail = true
			case "deadline":
				p.wait = true
				p.deadlineAfter = 20 * time.Millisecond
				p.entered = make(chan struct{})
			}
			factory := func(Settings, string) (Provider, error) {
				if name == "provider construction" {
					return nil, errors.New("private-provider-body")
				}
				return p, nil
			}
			var result SnapshotResult
			var err error
			if name == "deadline" {
				done := make(chan struct{})
				go func() {
					result, err = diagnoseSnapshot(ctx, snapshotFixture(), snapshotSettings(), "provider-private", true, factory, SnapshotOptions{})
					close(done)
				}()
				select {
				case <-p.entered:
				case <-time.After(5 * time.Second):
					t.Fatal("provider was not entered before the test deadline")
				}
				<-done
			} else {
				result, err = diagnoseSnapshot(ctx, snapshotFixture(), snapshotSettings(), "provider-private", true, factory, SnapshotOptions{})
			}
			if err == nil || result.Outcome != "failed" || result.Diagnosis != nil || result.Failure == "" || result.FinishedAt.IsZero() {
				t.Fatal(result, err)
			}
			if strings.Contains(err.Error(), "private-provider-body") || name != "provider construction" && !p.closed {
				t.Fatal("unsafe error or provider not closed", err)
			}
			if name == "deadline" && result.Failure != "timed_out" {
				t.Fatal(result.Failure)
			}
		})
	}
}

func TestSnapshotCancellationReachesProvider(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &snapshotProvider{wait: true, entered: make(chan struct{}), observedCancellation: make(chan struct{})}
	done := make(chan struct{})
	var result SnapshotResult
	var err error
	go func() {
		result, err = diagnoseSnapshot(ctx, snapshotFixture(), snapshotSettings(), "private", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{})
		close(done)
	}()
	select {
	case <-p.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not enter")
	}
	cancel()
	select {
	case <-p.observedCancellation:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not observe ctx.Done()")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("diagnosis did not stop")
	}
	if err == nil || result.Outcome != "failed" || result.Diagnosis != nil || !p.closed {
		t.Fatalf("unexpected cancellation result: %+v, %v, closed=%v", result, err, p.closed)
	}
}
