// Package testsupport supplies synthetic artifacts for tests, never live results.
package testsupport

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/scenarios"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/apimachinery/pkg/types"
)

func WriteScenarioReport(t testing.TB, root, run string) string {
	t.Helper()
	dir := filepath.Join(root, run)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	modified := false
	r := scenarios.Report{SchemaVersion: scenarios.SchemaVersion, RunID: run, Namespace: "case-ns", NamespaceUID: types.UID("namespace-" + run), Outcome: "complete", Cleanup: "deleted", BuildRevision: strings.Repeat("c", 40), BuildModified: &modified, Image: "fixture:test", Phases: []scenarios.Phase{}}
	for i, phase := range []string{"baseline", "incident-1", "recovered-1", "incident-2", "recovered-2"} {
		start := base.Add(time.Duration(i) * time.Minute)
		dep := tools.Target{Kind: "Deployment", Namespace: r.Namespace, Name: "app"}
		pod := tools.Target{Kind: "Pod", Namespace: r.Namespace, Name: fmt.Sprintf("pod-%d", i)}
		state, depStatus, podStatus := "healthy", "1/1 ready", "Ready"
		conditions := []map[string]string{}
		events := []map[string]string{}
		if i == 1 {
			state, depStatus, podStatus = "readiness_failed", "0/1 ready", "NotReady"
			events = append(events, map[string]string{"resourceId": pod.ID(), "reason": "Unhealthy", "message": "Readiness probe failed: HTTP 404"})
		}
		if i == 3 {
			state, depStatus, podStatus = "unschedulable", "0/1 ready", "Pending"
			conditions = append(conditions, map[string]string{"type": "PodScheduled", "status": "False", "reason": "Unschedulable"})
			events = append(events, map[string]string{"resourceId": pod.ID(), "reason": "FailedScheduling", "message": "No node matches selector"})
		}
		data := func(v any) json.RawMessage {
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			return raw
		}
		b := evidence.Bundle{SchemaVersion: evidence.SchemaVersion, Run: evidence.Run{SchemaVersion: evidence.SchemaVersion, Mode: "evidence-only", ID: fmt.Sprintf("capture-%s-%d", run, i), Target: dep, StartedAt: start.Add(time.Second)}, FinishedAt: start.Add(2 * time.Second), Outcome: "complete", Evidence: []tools.Evidence{
			{ID: "E1", Tool: "resource_status", Target: dep, CollectedAt: start.Add(time.Second), UID: "dep-uid", Version: "1", Data: data(map[string]any{"resource": map[string]any{"status": depStatus}})},
			{ID: "E2", Tool: "resource_status", Target: pod, CollectedAt: start.Add(time.Second), UID: "pod-uid", Version: "1", Data: data(map[string]any{"resource": map[string]any{"status": podStatus, "conditions": conditions}})},
			{ID: "E3", Tool: "events", Target: pod, CollectedAt: start.Add(time.Second), UID: "pod-uid", Version: "1", Data: data(events)},
		}}
		if err := b.Validate(); err != nil {
			t.Fatal(err)
		}
		file := fmt.Sprintf("phase-%03d.json", i)
		raw := data(b)
		if err := os.WriteFile(filepath.Join(dir, file), raw, 0600); err != nil {
			t.Fatal(err)
		}
		image := "sha256:" + strings.Repeat("b", 64)
		if i == 3 {
			image = ""
		}
		r.Phases = append(r.Phases, scenarios.Phase{Name: phase, Expectation: state, Verified: true, Bundle: file, StartedAt: start, FinishedAt: start.Add(3 * time.Second), ImageID: image})
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(filepath.Join(run, "report.json"))
}
