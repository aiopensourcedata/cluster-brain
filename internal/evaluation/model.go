// Package evaluation summarizes private local artifacts without model or cluster
// access. Structural completion and human semantic review remain separate.
package evaluation

import (
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const SchemaVersion = "cluster-brain/evaluation/v1"
const MaxFiles = 512

type Configuration struct {
	Provider          string `json:"provider"`
	ModelRequested    string `json:"modelRequested"`
	RoutedModel       string `json:"routedModel"`
	Strategy          string `json:"strategy"`
	PromptVersion     string `json:"promptVersion"`
	ContextTokens     int    `json:"contextTokens"`
	MaxOutputTokens   int    `json:"maxOutputTokens"`
	BuildRevision     string `json:"buildRevision"`
	BuildModified     *bool  `json:"buildModified"`
	BinarySHA256      string `json:"binarySha256,omitempty"`
	EndpointSHA256    string `json:"endpointSha256,omitempty"`
	PaidModelsAllowed *bool  `json:"paidModelsAllowed,omitempty"`
}

type Counts struct {
	Attempts             int `json:"attempts"`
	Complete             int `json:"complete"`
	Failed               int `json:"failed"`
	Assessments          int `json:"assessments"`
	Abstentions          int `json:"abstentions"`
	UniqueSnapshots      int `json:"uniqueSnapshots"`
	UniqueInputs         int `json:"uniqueInputs"`
	FirstAttemptComplete int `json:"firstAttemptComplete"`
	EventuallyComplete   int `json:"eventuallyComplete"`
}

type Latency struct {
	AllMedianSeconds      *float64 `json:"allMedianSeconds"`
	CompleteMedianSeconds *float64 `json:"completeMedianSeconds"`
	FailedMedianSeconds   *float64 `json:"failedMedianSeconds"`
}

type Attempt struct {
	Measurements    *ai.Measurements           `json:"measurements,omitempty"`
	ID              string                     `json:"id"`
	Files           []string                   `json:"files"`
	CohortID        string                     `json:"cohortId"`
	SourceSHA256    string                     `json:"sourceSha256"`
	InputSHA256     string                     `json:"inputSha256"`
	StartedAt       time.Time                  `json:"startedAt"`
	FinishedAt      time.Time                  `json:"finishedAt"`
	DurationSeconds float64                    `json:"durationSeconds"`
	Outcome         string                     `json:"outcome"`
	Failure         string                     `json:"failure,omitempty"`
	FailureStage    string                     `json:"failureStage,omitempty"`
	HTTPStatus      int                        `json:"httpStatus,omitempty"`
	FinishReason    string                     `json:"finishReason,omitempty"`
	Validation      *diagnosis.ShapeDiagnostic `json:"validation,omitempty"`
	Disposition     string                     `json:"disposition,omitempty"`
	Observations    int                        `json:"observations"`
	PossibleCauses  int                        `json:"possibleCauses"`
	Warnings        []string                   `json:"warnings"`
	PlanID          string                     `json:"planId,omitempty"`
	SlotID          string                     `json:"slotId,omitempty"`
}

type Cohort struct {
	ID            string        `json:"id"`
	Configuration Configuration `json:"configuration"`
	Counts        Counts        `json:"counts"`
	Latency       Latency       `json:"latency"`
	Warnings      []string      `json:"warnings"`
}

type Snapshot struct {
	SourceSHA256       string   `json:"sourceSha256"`
	Attempts           int      `json:"attempts"`
	FirstOutcome       string   `json:"firstOutcome"`
	EventuallyComplete bool     `json:"eventuallyComplete"`
	CohortIDs          []string `json:"cohortIds"`
}

type Issue struct {
	File string `json:"file"`
	Code string `json:"code"`
}

type Report struct {
	SchemaVersion      string         `json:"schemaVersion"`
	Counts             Counts         `json:"counts"`
	Latency            Latency        `json:"latency"`
	JSONFiles          int            `json:"jsonFiles"`
	DuplicateCopies    int            `json:"duplicateCopies"`
	MixedConfiguration bool           `json:"mixedConfiguration"`
	Attempts           []Attempt      `json:"attempts"`
	Cohorts            []Cohort       `json:"cohorts"`
	Snapshots          []Snapshot     `json:"snapshots"`
	Rejected           []Issue        `json:"rejected"`
	Ignored            []Issue        `json:"ignored"`
	Notices            []string       `json:"notices"`
	Reviews            *ReviewSummary `json:"reviews,omitempty"`
	PlanCoverage       *PlanCoverage  `json:"planCoverage,omitempty"`
}

type input struct {
	Target            tools.Target     `json:"target"`
	CaptureStartedAt  time.Time        `json:"captureStartedAt"`
	CaptureFinishedAt time.Time        `json:"captureFinishedAt"`
	Evidence          []tools.Evidence `json:"evidence"`
}

type artifact struct {
	ai.SnapshotResult
	BuildRevision     string `json:"buildRevision,omitempty"`
	BuildModified     *bool  `json:"buildModified,omitempty"`
	BinarySHA256      string `json:"binarySha256,omitempty"`
	EndpointSHA256    string `json:"endpointSha256,omitempty"`
	PaidModelsAllowed *bool  `json:"paidModelsAllowed,omitempty"`
	PlanID            string `json:"planId,omitempty"`
	SlotID            string `json:"slotId,omitempty"`
}

// Loaded records are private to the evaluator: raw input and generated text are
// not copied to the summary report. Review templates can explicitly expose claims.
type loaded struct {
	artifact    artifact
	input       input
	answer      *diagnosis.Answer
	config      Configuration
	attempt     Attempt
	executionID string
}
