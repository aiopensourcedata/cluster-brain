package evaluation

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
)

var digest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var failureCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,79}$`)

func hash(v any) string { raw, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func exactObject(raw []byte, t reflect.Type) bool { return jsoncheck.Fields(raw, t) }

func decode(raw []byte) (loaded, string) {
	var l loaded
	if len(raw) > evidence.MaxBundleBytes {
		return l, "file_too_large"
	}
	if jsoncheck.Unique(raw, 32) != nil {
		return l, "invalid_or_ambiguous_json"
	}
	var header struct {
		SchemaVersion string `json:"schemaVersion"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return l, "invalid_json"
	}
	if header.SchemaVersion != ai.SnapshotSchema {
		if strings.HasPrefix(header.SchemaVersion, "cluster-brain/snapshot-diagnosis/") {
			return l, "unsupported_snapshot_schema"
		}
		return l, "other_schema"
	}
	if !exactObject(raw, reflect.TypeOf(artifact{})) {
		return l, "unknown_artifact_fields"
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&l.artifact) != nil {
		return l, "invalid_artifact_fields"
	}
	a := &l.artifact
	if !a.Measurements.Validate() {
		return l, "invalid_measurements"
	}
	if (a.PlanID == "") != (a.SlotID == "") || a.PlanID != "" && (!digest.MatchString(a.PlanID) || !digest.MatchString(a.SlotID) || !digest.MatchString(a.BinarySHA256) || !digest.MatchString(a.EndpointSHA256) || a.PaidModelsAllowed == nil) {
		return l, "invalid_plan_binding"
	}
	if a.BinarySHA256 != "" && !digest.MatchString(a.BinarySHA256) || a.EndpointSHA256 != "" && !digest.MatchString(a.EndpointSHA256) {
		return l, "invalid_provenance_digest"
	}
	if !digest.MatchString(a.SourceSHA256) || !digest.MatchString(a.InputSHA256) {
		return l, "invalid_digest"
	}
	var compact bytes.Buffer
	if json.Compact(&compact, a.Input) != nil || fmt.Sprintf("%x", sha256.Sum256(compact.Bytes())) != a.InputSHA256 {
		return l, "input_hash_mismatch"
	}
	if compact.Len() > 32768 || !exactObject(a.Input, reflect.TypeOf(input{})) {
		return l, "invalid_input"
	}
	a.Input = append(json.RawMessage(nil), compact.Bytes()...)
	d = json.NewDecoder(bytes.NewReader(a.Input))
	d.DisallowUnknownFields()
	if d.Decode(&l.input) != nil || l.input.Target.Validate() != nil || l.input.Target.Kind == "Secret" {
		return l, "invalid_input"
	}
	b := evidence.Bundle{SchemaVersion: evidence.SchemaVersion, Run: evidence.Run{SchemaVersion: evidence.SchemaVersion, Mode: "evidence-only", ID: "offline-import", StartedAt: l.input.CaptureStartedAt, Target: l.input.Target}, FinishedAt: l.input.CaptureFinishedAt, Outcome: "complete", Evidence: l.input.Evidence}
	if b.Validate() != nil || len(l.input.Evidence) == 0 {
		return l, "invalid_evidence"
	}
	for _, e := range l.input.Evidence {
		if e.Target.Validate() != nil || e.Target.Kind == "Secret" {
			return l, "invalid_evidence_target"
		}
		switch e.Tool {
		case "resource_status", "events", "health_findings", "related_resources":
		default:
			return l, "unsupported_snapshot_tool"
		}
	}
	if a.StartedAt.IsZero() || a.FinishedAt.Before(a.StartedAt) {
		return l, "invalid_timestamps"
	}
	if !ai.SupportedProvider(a.Provider) || a.ModelRequested == "" || a.Strategy != "fixed-context-v1" || a.PromptVersion == "" || a.RoutedModel == "" || a.ContextTokens < 2048 || a.ContextTokens > 16384 || a.MaxOutputTokens < 256 || a.MaxOutputTokens > 4096 {
		return l, "invalid_configuration"
	}
	for _, s := range []string{a.ModelRequested, a.PromptVersion, a.RoutedModel, a.BuildRevision} {
		if len(s) > 200 || sanitize.Text(s) != s {
			return l, "unsafe_configuration_metadata"
		}
	}
	l.config = Configuration{Provider: a.Provider, ModelRequested: a.ModelRequested, RoutedModel: a.RoutedModel, Strategy: a.Strategy, PromptVersion: a.PromptVersion, ContextTokens: a.ContextTokens, MaxOutputTokens: a.MaxOutputTokens, BuildRevision: a.BuildRevision, BuildModified: a.BuildModified, BinarySHA256: a.BinarySHA256, EndpointSHA256: a.EndpointSHA256, PaidModelsAllowed: a.PaidModelsAllowed}
	l.attempt = Attempt{Measurements: a.Measurements, CohortID: hash(l.config), SourceSHA256: a.SourceSHA256, InputSHA256: a.InputSHA256, StartedAt: a.StartedAt, FinishedAt: a.FinishedAt, DurationSeconds: a.FinishedAt.Sub(a.StartedAt).Seconds(), Outcome: a.Outcome, Failure: a.Failure, Warnings: []string{}}
	l.attempt.PlanID, l.attempt.SlotID = a.PlanID, a.SlotID
	switch a.Outcome {
	case "complete":
		if a.Diagnosis == nil || a.Failure != "" || a.FailureDetails != nil {
			return l, "inconsistent_outcome"
		}
		var envelope struct {
			Diagnosis json.RawMessage `json:"diagnosis"`
		}
		_ = json.Unmarshal(raw, &envelope)
		var compactDiagnosis bytes.Buffer
		if json.Compact(&compactDiagnosis, envelope.Diagnosis) != nil {
			return l, "invalid_diagnosis"
		}
		answer, err := diagnosis.Decode(compactDiagnosis.Bytes(), l.input.Evidence)
		if err != nil {
			return l, "invalid_diagnosis"
		}
		l.answer = &answer
		l.attempt.Disposition = answer.Disposition
		l.attempt.Observations, l.attempt.PossibleCauses = len(answer.Observations), len(answer.PossibleCauses)
	case "failed":
		if !failureCode.MatchString(a.Failure) || a.Diagnosis != nil {
			return l, "inconsistent_outcome"
		}
		if a.FailureDetails == nil {
			l.attempt.Warnings = append(l.attempt.Warnings, "failure_details_missing")
		} else {
			fd := a.FailureDetails
			if fd.Validation != nil {
				if a.Failure != "structured_response_invalid" || fd.Stage != "validation" || !fd.Validation.Valid() {
					return l, "invalid_validation_diagnostic"
				}
				l.attempt.Validation = fd.Validation
			}
			if fd.Stage != "provider" && fd.Stage != "generation" && fd.Stage != "validation" {
				return l, "invalid_failure_stage"
			}
			if fd.HTTPStatus != 0 && (fd.HTTPStatus < 100 || fd.HTTPStatus > 599) {
				return l, "invalid_http_status"
			}
			switch fd.FinishReason {
			case "", "length", "content_filter", "insufficient_system_resource", "aborted":
			default:
				return l, "unknown_finish_reason"
			}
			l.attempt.FailureStage, l.attempt.HTTPStatus, l.attempt.FinishReason = fd.Stage, fd.HTTPStatus, fd.FinishReason
		}
	default:
		return l, "invalid_outcome"
	}
	// The execution identity detects contradictory edits/copies of one recorded
	// call; the content identity binds later reviews to its complete payload.
	l.executionID = hash(struct {
		Config, Source, Input string
		StartedAt             string
	}{l.attempt.CohortID, a.SourceSHA256, a.InputSHA256, a.StartedAt.String()})
	l.attempt.ID = hash(struct {
		Config, Source, Input string
		StartedAt, FinishedAt string
		Outcome, Failure      string
		Diagnosis             *diagnosis.Answer
		FailureDetails        *ai.FailureDetails
	}{l.attempt.CohortID, a.SourceSHA256, a.InputSHA256, a.StartedAt.String(), a.FinishedAt.String(), a.Outcome, a.Failure, a.Diagnosis, a.FailureDetails})
	if a.PlanID != "" {
		l.attempt.ID = hash([]string{l.attempt.ID, a.PlanID, a.SlotID})
	}
	// Large unused notices/error prose and unredacted model strings need not be
	// retained after fingerprinting. The review view uses the validated answer.
	a.Notice = ""
	a.Diagnosis = nil
	if a.FailureDetails != nil {
		a.FailureDetails.Message = ""
	}
	return l, ""
}
