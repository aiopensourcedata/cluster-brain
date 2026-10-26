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

const structuredInstruction = `Return only a JSON object, no markdown or surrounding prose, with this schema:
{"schemaVersion":"cluster-brain/diagnosis/v1","disposition":"assessment","observations":[{"id":"O1","text":"Observed status","evidenceIds":["E1"]}],"possibleCauses":[{"id":"C1","text":"Possible cause","supportingEvidenceIds":["E1"],"conflictingEvidenceIds":[],"uncertainty":"Why this is unconfirmed"}],"uncertainty":["Missing information"],"nextChecks":[{"text":"Suggested read-only check","evidenceIds":[],"scopeRequirement":"unknown"}]}
Use only exact returned evidence IDs in reference arrays. Do not place [E1]-style citations inside text fields. Maximum: 8 observations, 5 possible causes, 8 uncertainty items, 8 next checks; each text at most 512 bytes and reference list at most 8 IDs. All arrays are required; empty arrays are allowed except uncertainty. Each observation needs evidence. Each possible cause needs support and its own uncertainty; unavailable, disabled, truncated or not-applicable evidence cannot support or contradict a cause. Support and conflicting reference lists must not overlap. Next-check scopeRequirement is current, additional, or unknown: a suggestion, never authorization. If evidence is insufficient, use disposition "abstained", include abstentionReason, leave possibleCauses empty, and explain missing information. Otherwise omit abstentionReason and include observations. Never invent causes to fill the example. Suggested checks are not executed. No action, command, approval, or extra fields.`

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
		// it never embeds model text, field names, keys or evidence payloads.
		return "", responseProblem("structured_response_invalid", "validation", err.Error(), "")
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
