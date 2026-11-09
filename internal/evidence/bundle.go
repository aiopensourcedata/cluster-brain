// Package evidence defines portable investigation records. Records are explicit
// exports of already-sanitized stream data, not a server-side history database.
package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const SchemaVersion = "cluster-brain/evidence/v1"
const MaxBundleBytes = 2 << 20

// Run excludes credentials, endpoints, questions and chat history. ModelRequested
// is configuration, not a claim about the model ultimately selected by a router.
type Run struct {
	Mode              string       `json:"mode,omitempty"`
	SchemaVersion     string       `json:"schemaVersion"`
	ID                string       `json:"id"`
	StartedAt         time.Time    `json:"startedAt"`
	Target            tools.Target `json:"target"`
	Provider          string       `json:"provider"`
	ModelRequested    string       `json:"modelRequested"`
	ContextTokens     int          `json:"contextTokens"`
	IncludeLogs       bool         `json:"includeLogs"`
	IncludeRelated    bool         `json:"includeRelated"`
	ScopeVersion      string       `json:"scopeVersion,omitempty"`
	RetrievalStrategy string       `json:"retrievalStrategy,omitempty"`
	ResponseFormat    string       `json:"responseFormat,omitempty"`
}

type Bundle struct {
	SchemaVersion string            `json:"schemaVersion"`
	Run           Run               `json:"run"`
	FinishedAt    time.Time         `json:"finishedAt"`
	Outcome       string            `json:"outcome"`
	Scope         json.RawMessage   `json:"scope,omitempty"`
	Evidence      []tools.Evidence  `json:"evidence"`
	Answer        string            `json:"answer"`
	Warnings      []string          `json:"warnings"`
	Failure       string            `json:"failure,omitempty"`
	Retrieval     *Retrieval        `json:"retrieval,omitempty"`
	Diagnosis     *diagnosis.Answer `json:"diagnosis,omitempty"`
}

var evidenceID = regexp.MustCompile(`^E[1-9][0-9]*$`)

func (b Bundle) Validate() error {
	if b.SchemaVersion != SchemaVersion || b.Run.SchemaVersion != SchemaVersion {
		return errors.New("unsupported evidence bundle schema")
	}
	if b.Run.ID == "" || b.Run.StartedAt.IsZero() || b.FinishedAt.Before(b.Run.StartedAt) {
		return errors.New("missing run identity or invalid run timestamps")
	}
	if b.Run.Target.Kind == "" || b.Run.Target.Name == "" {
		return errors.New("missing investigation target")
	}
	if b.Outcome != "complete" && b.Outcome != "failed" {
		return errors.New("bundle must describe a terminal complete or failed run")
	}
	if b.Outcome == "failed" && b.Failure == "" || b.Outcome == "complete" && b.Failure != "" {
		return errors.New("failure must match run outcome")
	}
	if b.Run.Mode != "" && b.Run.Mode != "investigation" && b.Run.Mode != "evidence-only" {
		return errors.New("unsupported evidence run mode")
	}
	if b.Run.Mode == "evidence-only" && (b.Answer != "" || b.Diagnosis != nil || b.Run.Provider != "" || b.Run.ModelRequested != "" || b.Run.ResponseFormat == "structured-v1") {
		return errors.New("evidence-only runs cannot contain model output or provider configuration")
	}
	if len(b.Evidence) > 24 || len(b.Answer) > 16<<10 {
		return errors.New("bundle exceeds investigation bounds")
	}
	if b.Retrieval != nil && len(b.Retrieval.Records) > MaxRetrievalRecords {
		return errors.New("too many retrieval records")
	}
	seen := map[string]bool{}
	for _, e := range b.Evidence {
		if !evidenceID.MatchString(e.ID) || seen[e.ID] || e.Tool == "" || e.CollectedAt.IsZero() || !json.Valid(e.Data) {
			return fmt.Errorf("invalid or duplicate evidence entry %q", e.ID)
		}
		seen[e.ID] = true
	}
	if b.Run.ResponseFormat != "" && b.Run.ResponseFormat != "text" && b.Run.ResponseFormat != "structured-v1" {
		return errors.New("unsupported run response format")
	}
	if b.Diagnosis != nil {
		if b.Run.ResponseFormat != "structured-v1" {
			return errors.New("diagnosis does not match run response format")
		}
		if err := b.Diagnosis.Validate(b.Evidence); err != nil {
			return err
		}
		if b.Outcome == "complete" && b.Answer != b.Diagnosis.Render() {
			return errors.New("answer projection does not match structured diagnosis")
		}
	} else if b.Run.ResponseFormat == "structured-v1" && b.Outcome == "complete" {
		return errors.New("completed structured run is missing its diagnosis")
	}
	return b.validateRetrieval(seen)
}

func Decode(r io.Reader) (Bundle, error) {
	var b Bundle
	raw, err := io.ReadAll(io.LimitReader(r, MaxBundleBytes+1))
	if err != nil {
		return b, err
	}
	if len(raw) > MaxBundleBytes {
		return b, errors.New("bundle exceeds 2 MiB limit")
	}
	if jsoncheck.Unique(raw, 32) != nil || !jsoncheck.Fields(raw, reflect.TypeOf(b)) {
		return b, errors.New("invalid or ambiguous evidence bundle JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&b); err != nil {
		return b, errors.New("invalid evidence bundle JSON")
	}
	var envelope struct {
		Diagnosis json.RawMessage `json:"diagnosis"`
	}
	_ = json.Unmarshal(raw, &envelope)
	if len(envelope.Diagnosis) > 0 && string(envelope.Diagnosis) != "null" {
		answer, err := diagnosis.Decode(envelope.Diagnosis, b.Evidence)
		if err != nil {
			return b, err
		}
		b.Diagnosis = &answer
	}
	return b, b.Validate()
}
