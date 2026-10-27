package scenarios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const SeriesSchema = "cluster-brain/scenario-series/v1"
const MaxRepetitions = 12

type SeriesRun struct {
	Index      int    `json:"index"`
	ReportPath string `json:"reportPath"`
	Report     Report `json:"report"`
}

// SeriesReport is controller-only metadata. It must never enter model context.
type SeriesReport struct {
	SchemaVersion  string      `json:"schemaVersion"`
	Context        string      `json:"context"`
	Image          string      `json:"image"`
	Repetitions    int         `json:"repetitions"`
	CompletedRuns  int         `json:"completedRuns"`
	StartedAt      time.Time   `json:"startedAt"`
	FinishedAt     time.Time   `json:"finishedAt"`
	Outcome        string      `json:"outcome"`
	ErrorCode      string      `json:"errorCode,omitempty"`
	RuntimeImageID string      `json:"runtimeImageId,omitempty"`
	Runs           []SeriesRun `json:"runs"`
}

func (r *Runner) RunSeries(ctx context.Context, o Options, repetitions int) (SeriesReport, error) {
	if r.Admin == nil || r.Reader == nil {
		return SeriesReport{}, errors.New("admin and observer clients are required")
	}
	return runSeries(ctx, o, repetitions, r.Run)
}

func runSeries(ctx context.Context, o Options, repetitions int, run func(context.Context, Options) (Report, error)) (result SeriesReport, resultErr error) {
	if err := o.Validate(); err != nil {
		return result, err
	}
	if repetitions < 1 || repetitions > MaxRepetitions {
		return result, errors.New("repetitions must be 1–12")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := os.Mkdir(o.Output, 0700); err != nil {
		return result, errors.New("series output directory must be new and its parent must exist")
	}
	result = SeriesReport{SchemaVersion: SeriesSchema, Context: o.Context, Image: o.Image, Repetitions: repetitions, StartedAt: time.Now().UTC(), Outcome: "failed", Runs: []SeriesRun{}}
	// Persist the requested population before any mutation. Every child retains
	// its own controller plan/report; no automatic resume or reinjection occurs.
	if err := save(o.Output, "series-plan.json", struct {
		SchemaVersion       string    `json:"schemaVersion"`
		Context             string    `json:"context"`
		Image               string    `json:"image"`
		PullNever           bool      `json:"pullNever"`
		Repetitions         int       `json:"repetitions"`
		PhaseTimeoutSeconds float64   `json:"phaseTimeoutSeconds"`
		StartedAt           time.Time `json:"startedAt"`
	}{SeriesSchema, o.Context, o.Image, o.PullNever, repetitions, o.PhaseTimeout.Seconds(), result.StartedAt}); err != nil {
		return result, errors.New("could not save series plan; no runs started")
	}
	defer func() {
		result.FinishedAt = time.Now().UTC()
		if resultErr != nil && result.ErrorCode == "" {
			result.ErrorCode = "series_failed"
		}
		if err := save(o.Output, "series-report.json", result); err != nil {
			result.Outcome = "failed"
			result.ErrorCode = "artifact_write_failed"
			resultErr = errors.New("could not save series report; inspect retained child reports")
		}
	}()
	runIDs, namespaces, uids := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for index := 1; index <= repetitions; index++ {
		if err := ctx.Err(); err != nil {
			result.ErrorCode = "canceled"
			return result, err
		}
		name := fmt.Sprintf("run-%03d", index)
		child := o
		child.Output = filepath.Join(o.Output, name)
		report, err := run(ctx, child)
		result.Runs = append(result.Runs, SeriesRun{Index: index, ReportPath: name + "/report.json", Report: report})
		if err != nil || report.Outcome != "complete" || report.Cleanup != "deleted" {
			result.ErrorCode = "run_failed"
			return result, errors.New("series stopped after failed run or cleanup; inspect retained reports")
		}
		if report.SchemaVersion != SchemaVersion || report.Context != o.Context || report.Image != o.Image || report.RunID == "" || report.Namespace == "" || report.NamespaceUID == "" || runIDs[report.RunID] || namespaces[report.Namespace] || uids[string(report.NamespaceUID)] {
			result.ErrorCode = "run_identity_mismatch"
			return result, errors.New("series run identities are missing, repeated or inconsistent")
		}
		runIDs[report.RunID], namespaces[report.Namespace], uids[string(report.NamespaceUID)] = true, true, true
		order := []string{"baseline", "incident-1", "recovered-1", "incident-2", "recovered-2"}
		if len(report.Phases) != len(order) {
			result.ErrorCode = "phase_incomplete"
			return result, errors.New("series run does not contain all verified phases")
		}
		for i, p := range report.Phases {
			if !p.Verified || p.Name != order[i] || p.Bundle != fmt.Sprintf("phase-%03d.json", i) {
				result.ErrorCode = "phase_incomplete"
				return result, errors.New("series phase verification or artifact mapping is incomplete")
			}
		}
		imageID := report.Phases[0].ImageID
		if imageID == "" {
			result.ErrorCode = "runtime_image_missing"
			return result, errors.New("series requires a verified baseline runtime image")
		}
		if result.RuntimeImageID == "" {
			result.RuntimeImageID = imageID
		}
		for _, p := range report.Phases {
			if p.ImageID != "" && p.ImageID != result.RuntimeImageID {
				result.ErrorCode = "runtime_image_changed"
				return result, errors.New("runtime image changed between series phases or runs")
			}
		}
		result.CompletedRuns++
	}
	result.Outcome = "complete"
	return result, nil
}
