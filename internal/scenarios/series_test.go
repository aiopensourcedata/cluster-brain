package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestControlledSeriesRecreatesWorkloadsAndCleansEachNamespace(t *testing.T) {
	r, client := controlledRunner(t)
	o := options(t)
	report, err := r.RunSeries(context.Background(), o, 3)
	if err != nil || report.Outcome != "complete" || report.CompletedRuns != 3 || len(report.Runs) != 3 {
		t.Fatal(report, err)
	}
	uids := map[types.UID]bool{}
	for i, run := range report.Runs {
		if run.Index != i+1 || run.Report.Cleanup != "deleted" || uids[run.Report.NamespaceUID] || len(run.Report.Phases) != 5 {
			t.Fatal(run)
		}
		uids[run.Report.NamespaceUID] = true
		if _, err := os.Stat(filepath.Join(o.Output, run.ReportPath)); err != nil {
			t.Fatal(err)
		}
	}
	namespaces, err := client.CoreV1().Namespaces().List(context.Background(), metav1.ListOptions{})
	if err != nil || len(namespaces.Items) != 1 || namespaces.Items[0].Name != "keep" {
		t.Fatal(namespaces, err)
	}
	for _, name := range []string{"series-plan.json", "series-report.json"} {
		info, err := os.Stat(filepath.Join(o.Output, name))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal(info, err)
		}
	}
	before := len(client.Actions())
	if _, err := r.RunSeries(context.Background(), o, 3); err == nil || len(client.Actions()) != before {
		t.Fatal("existing series reused or caused mutations", err)
	}
}

func syntheticReport(o Options, index int) Report {
	now := time.Now().UTC()
	r := Report{SchemaVersion: SchemaVersion, RunID: fmt.Sprintf("run%d", index), Context: o.Context, Namespace: fmt.Sprintf("ns%d", index), NamespaceUID: types.UID(fmt.Sprintf("uid%d", index)), Image: o.Image, Outcome: "complete", Cleanup: "deleted", StartedAt: now, FinishedAt: now}
	for i, name := range []string{"baseline", "incident-1", "recovered-1", "incident-2", "recovered-2"} {
		r.Phases = append(r.Phases, Phase{Name: name, Verified: true, Bundle: fmt.Sprintf("phase-%03d.json", i), ImageID: "sha256:fixture", StartedAt: now, FinishedAt: now})
	}
	return r
}

func TestSeriesStopsAfterFailureCleanupIdentityOrImageProblems(t *testing.T) {
	for _, mode := range []string{"run failure", "cleanup", "run id", "namespace", "namespace uid", "image", "phase", "missing image", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			o := options(t)
			calls := 0
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r, err := runSeries(ctx, o, 3, func(ctx context.Context, child Options) (Report, error) {
				calls++
				r := syntheticReport(child, calls)
				if calls == 2 {
					switch mode {
					case "run failure":
						r.Outcome = "failed"
						return r, errors.New("private-api-response")
					case "cleanup":
						r.Cleanup = "failed_timeout"
					case "run id":
						r.RunID = "run1"
					case "namespace":
						r.Namespace = "ns1"
					case "namespace uid":
						r.NamespaceUID = "uid1"
					case "image":
						r.Phases[0].ImageID = "sha256:changed"
					case "phase":
						r.Phases[1].Verified = false
					case "missing image":
						r.Phases[0].ImageID = ""
					case "cancel":
						cancel()
					}
				}
				return r, nil
			})
			if err == nil || calls != 2 || r.Outcome != "failed" || len(r.Runs) != 2 {
				t.Fatal(r, err, calls)
			}
			if mode != "cancel" && r.CompletedRuns != 1 {
				t.Fatal(r)
			}
			raw, readErr := os.ReadFile(filepath.Join(o.Output, "series-report.json"))
			if readErr != nil || strings.Contains(string(raw), "private-api-response") || strings.Contains(err.Error(), "private-api-response") {
				t.Fatal("unsafe or missing report", readErr, err)
			}
		})
	}
}

func TestSeriesRejectsInvalidBoundsConsentAndCanceledContextBeforeMutation(t *testing.T) {
	for _, mode := range []string{"zero", "too many", "consent", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			r, client := controlledRunner(t)
			o := options(t)
			n := 3
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "zero":
				n = 0
			case "too many":
				n = 13
			case "consent":
				o.AllowMutations = false
			case "cancelled":
				cancel()
			}
			if _, err := r.RunSeries(ctx, o, n); err == nil || len(client.Actions()) != 0 {
				t.Fatal(err)
			}
			if _, err := os.Stat(o.Output); !os.IsNotExist(err) {
				t.Fatal("invalid series created output")
			}
		})
	}
}

func TestSeriesReportCollisionIsRetainedAndFails(t *testing.T) {
	o := options(t)
	r, err := runSeries(context.Background(), o, 1, func(ctx context.Context, child Options) (Report, error) {
		if err := os.WriteFile(filepath.Join(o.Output, "series-report.json"), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		return syntheticReport(child, 1), nil
	})
	if err == nil || r.Outcome != "failed" || r.ErrorCode != "artifact_write_failed" {
		t.Fatal(r, err)
	}
	raw, _ := os.ReadFile(filepath.Join(o.Output, "series-report.json"))
	if string(raw) != "keep" {
		t.Fatal("collision overwritten")
	}
	plan, _ := os.ReadFile(filepath.Join(o.Output, "series-plan.json"))
	var v map[string]any
	if json.Unmarshal(plan, &v) != nil || v["repetitions"] != float64(1) {
		t.Fatal("requested population missing")
	}
}
