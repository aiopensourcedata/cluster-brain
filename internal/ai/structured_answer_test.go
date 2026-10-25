package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
)

type structuredProvider struct {
	raw      string
	fail     error
	onAnswer func()
	requests []Generation
	closed   bool
}

func (p *structuredProvider) Close()                                   { p.closed = true }
func (p *structuredProvider) Models(context.Context) ([]string, error) { return []string{"test"}, nil }
func (p *structuredProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	p.requests = append(p.requests, g)
	if len(p.requests) == 1 {
		return emit(`{"tools":["events"]}`)
	}
	if p.onAnswer != nil {
		p.onAnswer()
	}
	// Splitting in the middle exercises buffering across arbitrary SDK deltas.
	for _, part := range []string{p.raw[:len(p.raw)/2], p.raw[len(p.raw)/2:]} {
		if err := emit(part); err != nil {
			return err
		}
	}
	return p.fail
}
func structuredJSON() string {
	a := diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Pod is Pending known-credential", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"No cause established"}, NextChecks: []diagnosis.NextCheck{{Text: "Review dependencies", EvidenceIDs: []string{}, ScopeRequirement: "additional"}}}
	raw, _ := json.Marshal(a)
	return string(raw)
}

func TestStructuredInvestigationBuffersValidatesRedactsAndCaptures(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	p := &structuredProvider{raw: structuredJSON()}
	s.factory = func(Settings, string) (Provider, error) { return p, nil }
	r := request()
	r.ResponseFormat = StructuredResponse
	var stream strings.Builder
	events := []string{}
	err := s.Investigate(context.Background(), policy.Operator(), r, func(event string, value any) error {
		events = append(events, event)
		raw, _ := json.Marshal(value)
		stream.WriteString("event: " + event + "\ndata: " + string(raw) + "\n\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.requests) != 2 || !p.requests[1].JSON || !p.closed {
		t.Fatal("incorrect structured provider lifecycle", p)
	}
	if strings.Contains(stream.String(), "known-credential") || strings.Contains(stream.String(), `"text":"{`) {
		t.Fatal("raw model output escaped buffering")
	}
	b, err := evidence.Capture(strings.NewReader(stream.String()))
	if err != nil || b.Diagnosis == nil || b.Run.ResponseFormat != StructuredResponse || b.Answer != b.Diagnosis.Render() || len(b.Warnings) == 0 {
		t.Fatal(b, err)
	}
	report, err := evidence.Inspect(b)
	if err != nil || report.Diagnosis == nil || report.Diagnosis.Observations != 1 {
		t.Fatal(report, err)
	}
	position := func(name string) int {
		for i, event := range events {
			if event == name {
				return i
			}
		}
		return -1
	}
	if position("diagnosis") < 0 || position("diagnosis") >= position("token") || position("token") >= position("done") {
		t.Fatal(events)
	}
}

func TestInvalidOrIncompleteStructuredOutputIsNeverEmitted(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		fail      error
	}{
		{"invalid JSON", "private-output-not-for-client", nil},
		{"unknown evidence", strings.Replace(structuredJSON(), `"E1"`, `"E999"`, 1), nil},
		{"unknown fields", strings.TrimSuffix(structuredJSON(), "}") + `,"private-key-name":"sensitive"}`, nil},
		{"oversized", strings.Repeat("x", diagnosis.MaxBytes+1), nil},
		{"partial provider failure", structuredJSON(), errors.New("provider unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testService(t)
			defer s.Close()
			p := &structuredProvider{raw: tc.raw, fail: tc.fail}
			s.factory = func(Settings, string) (Provider, error) { return p, nil }
			r := request()
			r.ResponseFormat = StructuredResponse
			err := s.Investigate(context.Background(), policy.Operator(), r, func(event string, value any) error {
				if event == "diagnosis" || event == "token" || event == "done" {
					t.Fatal("invalid structured output published", event)
				}
				return nil
			})
			if err == nil || len(p.requests) != 2 || !p.closed || strings.Contains(err.Error(), "private-output") || strings.Contains(err.Error(), "private-key-name") {
				t.Fatal(err, p)
			}
		})
	}
}

func TestStructuredCancellationAndDeliveryFailureStopOutput(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &structuredProvider{raw: structuredJSON(), onAnswer: cancel}
	s.factory = func(Settings, string) (Provider, error) { return p, nil }
	r := request()
	r.ResponseFormat = StructuredResponse
	err := s.Investigate(ctx, policy.Operator(), r, func(event string, value any) error {
		if event == "token" || event == "diagnosis" || event == "done" {
			t.Fatal("canceled answer was published")
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p = &structuredProvider{raw: structuredJSON()}
	s.factory = func(Settings, string) (Provider, error) { return p, nil }
	sentinel := errors.New("client disconnected")
	err = s.Investigate(context.Background(), policy.Operator(), r, func(event string, value any) error {
		if event == "diagnosis" {
			return sentinel
		}
		if event == "token" || event == "done" {
			t.Fatal("continued after delivery failure")
		}
		return nil
	})
	if !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
}
