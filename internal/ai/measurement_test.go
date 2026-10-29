package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestDirectAccountingFinalEmptyChoices(t *testing.T) {
	p := directFixture(t, "deepseek", func(r *http.Request) (*http.Response, error) {
		return providerResponse(200, "text/event-stream", `data: {"model":"reported-model","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":"stop"}]}`+"\n\n"+`data: {"model":"reported-model","choices":[],"usage":{"prompt_tokens":23,"completion_tokens":5,"total_tokens":28}}`+"\n\ndata: [DONE]\n\n"), nil
	})
	defer p.Close()
	m := &Measurements{}
	proxy := measuredProvider{Provider: p, measurement: m}
	if err := proxy.Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if m.Model != "reported-model" || m.InputTokens == nil || *m.InputTokens != 23 || m.OutputTokens == nil || *m.OutputTokens != 5 || m.CostUSD != nil || m.FirstContentSeconds == nil || !m.Validate() {
		t.Fatalf("incorrect accounting: %+v", m)
	}
}

func TestSnapshotMeasurementsRetainedOnFailure(t *testing.T) {
	p := &snapshotProvider{raw: "invalid JSON"}
	result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), snapshotSettings(), "private-key", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{})
	if err == nil || result.Measurements == nil || result.Measurements.FirstContentSeconds == nil || result.Measurements.CostUSD != nil || result.Measurements.InputTokens != nil || !result.Measurements.Validate() {
		t.Fatalf("missing failure accounting: %+v %v", result, err)
	}
}

func TestAccountingValidation(t *testing.T) {
	for _, s := range []string{"-1", "NaN", "1/2", "1e6", "+1", ""} {
		if validCost(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"0", "0.00023", "1.25"} {
		if !validCost(s) {
			t.Fatal(s)
		}
	}
	// Negative counters must never enter a report.
	n := int64(-1)
	if (&Measurements{ProviderMetadata: ProviderMetadata{InputTokens: &n}}).Validate() {
		t.Fatal("negative usage accepted")
	}
}

func TestMeasuredCallbackFailurePreserved(t *testing.T) {
	p := &snapshotProvider{raw: "hello"}
	m := &Measurements{}
	want := errors.New("consumer stopped")
	err := (measuredProvider{Provider: p, measurement: m}).Stream(context.Background(), Generation{}, func(string) error { return want })
	if !errors.Is(err, want) || m.FirstContentSeconds == nil || strings.Contains(m.Model, "hello") {
		t.Fatal(m, err)
	}
}

func TestOpenRouterReportedCostAndModel(t *testing.T) {
	p := openRouterFixture(t, func(*http.Request) (*http.Response, error) {
		return providerResponse(200, "text/event-stream", chunk("hello", "stop")+`data: {"id":"test","model":"resolved-model","created":1,"object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110,"cost":0.0000003}}`+"\n\ndata: [DONE]\n\n"), nil
	})
	m := &Measurements{}
	if err := (measuredProvider{Provider: p, measurement: m}).Stream(context.Background(), Generation{MaxTokens: 128}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if m.Model != "resolved-model" || m.CostUSD == nil || *m.CostUSD != "0.0000003" || m.InputTokens == nil || *m.InputTokens != 100 {
		t.Fatalf("incorrect OpenRouter accounting: %+v", m)
	}
}
