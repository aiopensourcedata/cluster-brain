package scenarios

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

var errIdentity = errors.New("resource identity changed")
var errUnexpected = errors.New("unexpected permissions or state")
var errIncomplete = errors.New("snapshot exceeded bounds")

func (r *Runner) Run(ctx context.Context, o Options) (report Report, resultErr error) {
	if err := o.Validate(); err != nil {
		return report, err
	}
	if r.Admin == nil || r.Reader == nil {
		return report, errors.New("admin and observer clients are required")
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if err := os.Mkdir(o.Output, 0700); err != nil {
		return report, errors.New("output directory must be new and its parent must exist")
	}
	runID := strings.ToLower(rand.Text()[:12])
	ns := "cb-check-" + runID
	report = Report{SchemaVersion: SchemaVersion, RunID: runID, Context: o.Context, Namespace: ns, Image: o.Image, PullPolicy: "IfNotPresent", StartedAt: time.Now().UTC(), Outcome: "failed", Cleanup: "not_created", Phases: []Phase{}}
	report.PhaseTimeoutSeconds = o.PhaseTimeout.Seconds()
	report.PollIntervalSeconds = r.PollInterval.Seconds()
	if report.PollIntervalSeconds <= 0 {
		report.PollIntervalSeconds = 1
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				report.BuildRevision = setting.Value
			}
			if setting.Key == "vcs.modified" {
				report.BuildModified = ptr.To(setting.Value == "true")
			}
		}
	}
	if o.PullNever {
		report.PullPolicy = "Never"
	}
	defer func() {
		if report.NamespaceUID != "" {
			cleanup, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			err := r.cleanup(cleanup, ns, report.NamespaceUID, runID)
			cancel()
			if err != nil {
				report.Cleanup = "failed_" + errorCode(err)
				if resultErr == nil {
					resultErr = errors.New("scenario cleanup failed; inspect report.json")
				}
			} else {
				report.Cleanup = "deleted"
			}
		}
		if resultErr != nil {
			report.Outcome = "failed"
			if report.ErrorCode == "" {
				report.ErrorCode = errorCode(resultErr)
			}
		}
		report.FinishedAt = time.Now().UTC()
		if err := save(o.Output, "report.json", report); err != nil {
			report.Outcome, report.ErrorCode = "failed", "artifact_write_failed"
			resultErr = errors.New("could not save scenario report")
		}
	}()
	// Only this private file maps phases to faults. It never enters the observer.
	plan := []struct {
		Name        string `json:"name"`
		Expectation string `json:"expectation"`
	}{{"baseline", "healthy"}, {"incident-1", "readiness_failed"}, {"recovered-1", "healthy"}, {"incident-2", "unschedulable"}, {"recovered-2", "healthy"}}
	if err := save(o.Output, "controller.json", struct {
		SchemaVersion string `json:"schemaVersion"`
		RunID         string `json:"runId"`
		Namespace     string `json:"namespace"`
		Plan          any    `json:"plan"`
	}{SchemaVersion, runID, ns, plan}); err != nil {
		return report, errors.New("could not save private controller plan")
	}
	setup, cancel := context.WithTimeout(ctx, o.PhaseTimeout)
	object, err := r.Admin.CoreV1().Namespaces().Create(setup, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns, Labels: map[string]string{ownerLabel: runID, "pod-security.kubernetes.io/enforce": "restricted"}}}, metav1.CreateOptions{})
	if err != nil {
		cancel()
		report.ErrorCode = errorCode(err)
		return report, errors.New("could not create disposable namespace")
	}
	report.NamespaceUID = object.UID
	if report.NamespaceUID == "" {
		report.Cleanup = "identity_unverified"
		cancel()
		return report, errIdentity
	}
	if err := r.createReader(setup, ns); err != nil {
		cancel()
		report.ErrorCode = errorCode(err)
		return report, errors.New("could not configure read-only observer")
	}
	reader, err := r.Reader(setup, ns)
	if err != nil {
		cancel()
		report.ErrorCode = errorCode(err)
		return report, errors.New("could not establish read-only observer")
	}
	if err := waitReader(setup, reader, ns); err != nil {
		cancel()
		report.ErrorCode = errorCode(err)
		return report, errors.New("observer authorization checks failed")
	}
	uid, err := r.createWorkload(setup, ns, o.Image, o.PullNever)
	cancel()
	if err != nil {
		report.ErrorCode = errorCode(err)
		return report, errors.New("could not create test workload")
	}
	if uid == "" {
		return report, errIdentity
	}
	baselineImageID := ""
	for index, step := range plan {
		phase := Phase{Name: step.Name, Expectation: step.Expectation, StartedAt: time.Now().UTC()}
		phaseCtx, phaseCancel := context.WithTimeout(ctx, o.PhaseTimeout)
		if index > 0 {
			err = r.transition(phaseCtx, ns, uid, step.Expectation, runID)
		}
		var control state
		if err == nil {
			control, err = r.wait(phaseCtx, r.Admin, ns, uid, o.Image, step.Expectation, runID)
		}
		if err == nil {
			phase.ImageID = control.imageID()
			if baselineImageID == "" {
				baselineImageID = phase.ImageID
			}
			if phase.ImageID != "" && phase.ImageID != baselineImageID {
				err = errIdentity
			}
		}
		if err == nil {
			observed, readErr := readState(phaseCtx, reader, ns)
			err = readErr
			if err == nil && !observed.matches(uid, o.Image, step.Expectation, runID) {
				err = errUnexpected
			}
			if err == nil {
				bundle, observeErr := observe(phaseCtx, observed, ns)
				err = observeErr
				if err == nil {
					name := fmt.Sprintf("phase-%03d.json", index)
					err = save(o.Output, name, bundle)
					if err == nil {
						phase.Bundle = name
					}
				}
			}
		}
		phaseCancel()
		phase.FinishedAt = time.Now().UTC()
		phase.Verified = err == nil
		if err != nil {
			phase.ErrorCode = errorCode(err)
		}
		report.Phases = append(report.Phases, phase)
		if err != nil {
			report.ErrorCode = errorCode(err)
			return report, errors.New("scenario phase failed; inspect report.json")
		}
	}
	report.Outcome = "complete"
	return report, nil
}

func (r *Runner) cleanup(ctx context.Context, ns string, uid types.UID, runID string) error {
	interval := r.PollInterval
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		object, err := r.Admin.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if uid == "" || object.UID != uid || object.Labels[ownerLabel] != runID {
			return errIdentity
		}
		err = r.Admin.CoreV1().Namespaces().Delete(ctx, ns, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: ptr.To(object.ResourceVersion)}})
		if apierrors.IsConflict(err) {
			// Retry only after checking ownership again; never drop preconditions.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
			continue
		}
		if err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		break
	}
	for {
		current, err := r.Admin.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if current.UID != uid {
			return errIdentity
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func save(dir, name string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(raw)+1 > 2<<20 {
		return errIncomplete
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(raw, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
func errorCode(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded), apierrors.IsTimeout(err):
		return "timeout"
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return "forbidden"
	case errors.Is(err, errIdentity):
		return "identity_changed"
	case errors.Is(err, errUnexpected):
		return "unexpected_state_or_permissions"
	case errors.Is(err, errIncomplete):
		return "incomplete_snapshot"
	default:
		return "operation_failed"
	}
}
