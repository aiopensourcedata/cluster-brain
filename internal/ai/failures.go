package ai

import (
	"context"
	"errors"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
)

// FailureDetails contains only platform-defined descriptions and metadata. Never
// put raw provider bodies, generated text, URLs, credentials or unknown finish
// reasons here. This is safe to retain even when a provider reflects a secret.
type FailureDetails struct {
	Stage        string                     `json:"stage"`
	Message      string                     `json:"message"`
	HTTPStatus   int                        `json:"httpStatus,omitempty"`
	FinishReason string                     `json:"finishReason,omitempty"`
	Validation   *diagnosis.ShapeDiagnostic `json:"validation,omitempty"`
}

type responseFailure struct {
	code    string
	details FailureDetails
}

func (e *responseFailure) Error() string { return e.details.Message }

func responseProblem(code, stage, message, finish string) error {
	return &responseFailure{code: code, details: FailureDetails{Stage: stage, Message: message, FinishReason: finish}}
}

func finishProblem(reason string) error {
	switch reason {
	case "length":
		return responseProblem("response_token_limit", "generation", "Provider response reached its output-token limit; partial output was discarded.", "length")
	case "content_filter":
		return responseProblem("response_filtered", "generation", "Provider filtered the response; no complete interpretation was produced.", "content_filter")
	case "tool_calls", "function_call":
		return responseProblem("response_tool_call_refused", "generation", "Provider returned an unauthorized tool call.", "")
	case "insufficient_system_resource", "aborted":
		return responseProblem("response_interrupted", "generation", "Provider interrupted the response before completion.", reason)
	default:
		return responseProblem("response_incomplete", "generation", "Provider stream ended without a supported completion reason.", "")
	}
}

func httpFailure(status int) (string, FailureDetails) {
	d := FailureDetails{Stage: "provider", Message: "Provider request failed; check availability and configuration."}
	if status >= 100 && status <= 599 {
		d.HTTPStatus = status
	}
	code := "provider_failed"
	switch status {
	case 400, 422:
		code, d.Message = "provider_request_rejected", "Provider rejected the request; check model ID, supported parameters and limits."
	case 401, 403:
		code, d.Message = "provider_authentication_failed", "Provider authentication failed; check the API key and account permissions."
	case 402:
		code, d.Message = "provider_balance_exhausted", "Provider account balance or billing settings prevent this request."
	case 404:
		code, d.Message = "provider_model_unavailable", "Provider model or API is unavailable; use a model ID available to your account."
	case 429:
		code, d.Message = "provider_rate_limited", "Provider rate or usage limit reached; check account quota before retrying."
	case 301, 302, 303, 307, 308:
		code, d.Message = "provider_redirect_blocked", "Provider redirect was refused; use the approved API origin."
	default:
		if status >= 500 && status <= 599 {
			code = "provider_unavailable"
		}
	}
	return code, d
}

func describeFailure(err error) (string, FailureDetails) {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed_out", FailureDetails{Stage: "generation", Message: "Investigation deadline exceeded; no complete interpretation was produced."}
	}
	if errors.Is(err, context.Canceled) {
		return "canceled", FailureDetails{Stage: "generation", Message: "Investigation was canceled."}
	}
	var response *responseFailure
	if errors.As(err, &response) {
		return response.code, response.details
	}
	var direct *directHTTPError
	if errors.As(err, &direct) {
		return httpFailure(direct.status)
	}
	var router *providerHTTPError
	if errors.As(err, &router) {
		return httpFailure(router.status)
	}
	return "provider_failed", FailureDetails{Stage: "provider", Message: "Provider request or stream failed; check endpoint connectivity, model compatibility and credentials."}
}
