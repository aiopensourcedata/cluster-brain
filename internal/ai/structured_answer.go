package ai

import (
	"context"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const TextResponse = "text"
const StructuredResponse = "structured-v1"
const defaultStructuredOutputTokens = 1024

func (r Investigation) responseFormat() string {
	if r.ResponseFormat == "" {
		return TextResponse
	}
	return r.ResponseFormat
}

func synthesize(ctx context.Context, provider Provider, messages []Message, format string, known []string, evidence []tools.Evidence, emit Emit) (string, error) {
	if format == TextResponse {
		return streamTextAnswer(ctx, provider, messages, known, emit)
	}
	return synthesizeStructured(ctx, provider, messages, known, evidence, defaultStructuredOutputTokens, emit)
}

func synthesizeStructured(ctx context.Context, provider Provider, messages []Message, known []string, evidence []tools.Evidence, maxOutputTokens int, emit Emit) (string, error) {
	if err := emit("progress", map[string]string{"message": "Preparing a structured interpretation"}); err != nil {
		return "", err
	}
	var raw strings.Builder
	var outputErr error
	err := provider.Stream(ctx, Generation{Messages: messages, MaxTokens: maxOutputTokens, JSON: true}, func(delta string) error {
		if raw.Len()+len(delta) > diagnosis.MaxBytes {
			outputErr = responseProblem("response_size_limit", "generation", "Structured model response exceeded the 16 KiB output limit.", "")
			return outputErr
		}
		raw.WriteString(delta)
		return ctx.Err()
	})
	if outputErr != nil {
		return "", outputErr
	}
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	answer, err := diagnosis.Decode([]byte(raw.String()), evidence, known...)
	if err != nil {
		// diagnosis.Decode returns only static, platform-owned validation messages;
		// it never embeds model text, unknown keys or evidence payloads. Shape
		// diagnostics use only known schema paths and fixed JSON type categories.
		return "", &responseFailure{code: "structured_response_invalid", details: FailureDetails{Stage: "validation", Message: err.Error(), Validation: diagnosis.ShapeDetails(err)}}
	}
	if err := emit("diagnosis", answer); err != nil {
		return "", err
	}
	text := answer.Render()
	if err := emit("token", map[string]string{"text": text}); err != nil {
		return "", err
	}
	return text, nil
}
