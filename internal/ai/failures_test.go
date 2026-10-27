package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestSnapshotRetainsSafeProviderHTTPDiagnosticsAcrossSDK(t *testing.T) {
	for status, want := range map[int]string{400: "provider_request_rejected", 401: "provider_authentication_failed", 402: "provider_balance_exhausted", 403: "provider_authentication_failed", 404: "provider_model_unavailable", 422: "provider_request_rejected", 429: "provider_rate_limited", 500: "provider_unavailable", 503: "provider_unavailable"} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			p := directFixture(t, "deepseek", func(*http.Request) (*http.Response, error) {
				return providerResponse(status, "application/json", `{"error":{"message":"private-body explicit-provider-key"}}`), nil
			})
			cfg := Settings{Provider: "deepseek", Endpoint: DeepSeekOrigin, Model: DefaultModel("deepseek"), AllowPaidModels: true, ContextTokens: 16384}
			result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), cfg, "explicit-provider-key", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{})
			if err == nil || result.Failure != want || result.FailureDetails == nil || result.FailureDetails.HTTPStatus != status || result.FailureDetails.Stage != "provider" {
				t.Fatal(result, err)
			}
			raw, _ := json.Marshal(result)
			if strings.Contains(string(raw), "private-body") || strings.Contains(string(raw), "explicit-provider-key") || strings.Contains(err.Error(), "private-body") {
				t.Fatal("provider body or key leaked")
			}
		})
	}
}

func TestSnapshotSeparatesTokenLimitsFromValidationErrors(t *testing.T) {
	for _, tc := range []struct{ name, body, code, stage, reason string }{
		{"token limit", chunk(`{"incomplete":`, "length"), "response_token_limit", "generation", "length"},
		{"unknown finish", chunk("private-output", "private-secret-reason"), "response_incomplete", "generation", ""},
		{"JSON syntax", chunk("private-output", "stop"), "structured_response_invalid", "validation", ""},
		{"unknown citation", chunk(strings.Replace(snapshotAnswer(), "E1", "E999", 1), "stop"), "structured_response_invalid", "validation", ""},
		{"cause uncertainty type", chunk(strings.Replace(causeExample, `"uncertainty":"A limitation on this explanation"`, `"uncertainty":["private-output"]`, 1), "stop"), "structured_response_invalid", "validation", ""},
		{"unknown private field", chunk(strings.Replace(assessmentExample, `"disposition":`, `"private-secret-reason":`, 1), "stop"), "structured_response_invalid", "validation", ""},
		{"content filtering", chunk("private-output", "content_filter"), "response_filtered", "generation", "content_filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := directFixture(t, "deepseek", func(*http.Request) (*http.Response, error) {
				return providerResponse(200, "text/event-stream", tc.body+"data: [DONE]\n\n"), nil
			})
			cfg := Settings{Provider: "deepseek", Endpoint: DeepSeekOrigin, Model: DefaultModel("deepseek"), AllowPaidModels: true, ContextTokens: 16384}
			result, err := diagnoseSnapshot(context.Background(), snapshotFixture(), cfg, "explicit-provider-key", true, func(Settings, string) (Provider, error) { return p, nil }, SnapshotOptions{})
			if err == nil || result.Failure != tc.code || result.Diagnosis != nil || result.FailureDetails == nil || result.FailureDetails.Stage != tc.stage || result.FailureDetails.FinishReason != tc.reason {
				t.Fatal(result, err)
			}
			if tc.name == "cause uncertainty type" && (result.FailureDetails.Validation == nil || result.FailureDetails.Validation.Path != "$.possibleCauses[].uncertainty" || result.FailureDetails.Validation.Actual != "array") {
				t.Fatal(result.FailureDetails)
			}
			if tc.name == "unknown private field" && (result.FailureDetails.Validation == nil || result.FailureDetails.Validation.Code != "unknown_field" || result.FailureDetails.Validation.Path != "$") {
				t.Fatal(result.FailureDetails)
			}
			raw, _ := json.Marshal(result)
			if strings.Contains(string(raw), "private-output") || strings.Contains(string(raw), "private-secret-reason") {
				t.Fatal("raw response text or unknown finish reason persisted")
			}
		})
	}
}

func TestDescribeUnknownErrorsNeverEchoesTheirMessage(t *testing.T) {
	code, detail := describeFailure(errors.New("private-key=do-not-persist"))
	if code != "provider_failed" || strings.Contains(detail.Message, "do-not-persist") {
		t.Fatal(code, detail)
	}
}
