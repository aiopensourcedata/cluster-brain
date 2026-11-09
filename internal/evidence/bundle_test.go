package evidence

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func fixture() Bundle {
	now := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	target := tools.Target{Kind: "Pod", Namespace: "team", Name: "app"}
	return Bundle{SchemaVersion: SchemaVersion,
		Run:        Run{SchemaVersion: SchemaVersion, ID: "run-one", StartedAt: now, Target: target, Provider: "ollama", ModelRequested: "test"},
		FinishedAt: now.Add(5 * time.Second), Outcome: "complete", Warnings: []string{},
		Evidence: []tools.Evidence{{ID: "E1", Tool: "resource_status", Target: target, UID: "pod-uid", Version: "opaque-v", Source: "kubernetes-informer-cache", CollectedAt: now.Add(time.Second), Data: json.RawMessage(`{"resource":{"status":"Pending"}}`)}},
		Answer:   "Pending [E1]."}
}

func TestDecodeRejectsUnknownOrDuplicateEnvelopeFields(t *testing.T) {
	raw, err := json.Marshal(fixture())
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	object["unknownEnvelopeField"] = json.RawMessage(`true`)
	unknown, _ := json.Marshal(object)
	if _, err := Decode(strings.NewReader(string(unknown))); err == nil {
		t.Fatal("unknown top-level field accepted")
	}
	duplicate := strings.Replace(string(raw), `"schemaVersion":`, `"schemaVersion":"duplicate","schemaVersion":`, 1)
	if _, err := Decode(strings.NewReader(duplicate)); err == nil {
		t.Fatal("duplicate top-level key accepted")
	}

	raw, _ = json.Marshal(fixture())
	object = map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &object)
	run := map[string]json.RawMessage{}
	_ = json.Unmarshal(object["run"], &run)
	run["unknownRunField"] = json.RawMessage(`true`)
	object["run"], _ = json.Marshal(run)
	nested, _ := json.Marshal(object)
	if _, err := Decode(strings.NewReader(string(nested))); err == nil {
		t.Fatal("unknown nested run field accepted")
	}
}

func frame(event string, value any) string {
	raw, _ := json.Marshal(value)
	return fmt.Sprintf("event: %s\ndata: %s\n\n", event, raw)
}

func stream(b Bundle, failed bool) string {
	s := frame("run", b.Run) + frame("evidence", b.Evidence[0]) + frame("token", map[string]string{"text": b.Answer})
	if failed {
		return s + frame("error", map[string]any{"message": "provider unavailable", "finishedAt": b.FinishedAt})
	}
	return s + frame("done", map[string]any{"warnings": []string{"limited evidence"}, "finishedAt": b.FinishedAt})
}

func TestCapturePreservesSuccessfulAndFailedEvidence(t *testing.T) {
	for _, failed := range []bool{false, true} {
		b, err := Capture(strings.NewReader(stream(fixture(), failed)))
		if err != nil {
			t.Fatal(err)
		}
		if b.Evidence[0].UID != "pod-uid" || b.Evidence[0].Version != "opaque-v" || b.Answer != fixture().Answer {
			t.Fatal(b)
		}
		if failed && (b.Outcome != "failed" || b.Failure == "") {
			t.Fatal("lost failed outcome", b)
		}
		if !failed && (b.Outcome != "complete" || len(b.Warnings) != 1) {
			t.Fatal(b)
		}
		raw, _ := json.Marshal(b)
		if _, err := Decode(strings.NewReader(string(raw))); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCaptureRejectsInvalidAndIncompleteStreams(t *testing.T) {
	b := fixture()
	for name, s := range map[string]string{
		"empty": "", "incomplete": frame("run", b.Run),
		"missing metadata":   frame("done", map[string]any{"finishedAt": b.FinishedAt}),
		"duplicate metadata": frame("run", b.Run) + stream(b, false),
		"bad evidence":       frame("run", b.Run) + "event: evidence\ndata: broken\n\n",
		"oversized line":     "data: " + strings.Repeat("a", 256<<10),
		"oversized answer":   frame("run", b.Run) + frame("token", map[string]string{"text": strings.Repeat("a", (16<<10)+1)}),
		"missing end time":   frame("run", b.Run) + frame("done", map[string]any{}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Capture(strings.NewReader(s)); err == nil {
				t.Fatal("invalid stream accepted")
			}
		})
	}
	large := frame("run", b.Run) + strings.Repeat(": heartbeat\n\n", MaxBundleBytes/10) + frame("done", map[string]any{"finishedAt": b.FinishedAt})
	if _, err := Capture(strings.NewReader(large)); err == nil {
		t.Fatal("unbounded stream accepted")
	}
}

func TestInspectReportsStructuralLimitationsWithoutInventingTruth(t *testing.T) {
	b := fixture()
	b.Answer = "Unsupported diagnosis [E999]. Repeated [E999]."
	b.Evidence = append(b.Evidence, tools.Evidence{ID: "E2", Tool: "events", CollectedAt: b.FinishedAt.Add(time.Second), Data: json.RawMessage(`{"status":"unavailable"}`)}, tools.Evidence{ID: "E3", Tool: "collection_limits", CollectedAt: b.Run.StartedAt, Data: json.RawMessage(`{"status":"truncated"}`)})
	r, err := Inspect(b)
	if err != nil {
		t.Fatal(err)
	}
	if r.CitationCount != 2 || len(r.UnknownCitations) != 1 || r.UnknownCitations[0] != "E999" || len(r.UncitedEvidence) != 3 {
		t.Fatal(r)
	}
	if len(r.MissingIdentity) != 2 || len(r.MissingSource) != 2 || len(r.UnavailableEvidence) != 1 || len(r.TruncatedEvidence) != 1 || len(r.FutureCollectionTimes) != 1 || r.MaxCollectionAgeSeconds != 5 {
		t.Fatal(r)
	}
	if !strings.Contains(r.Notice, "not source freshness") {
		t.Fatal("missing interpretation limits")
	}
}

func TestDecodeRejectsUnsupportedDuplicateAndOversizedBundles(t *testing.T) {
	for _, mutate := range []func(*Bundle){
		func(b *Bundle) { b.SchemaVersion = "v999" },
		func(b *Bundle) { b.Run.SchemaVersion = "v999" },
		func(b *Bundle) { b.Evidence = append(b.Evidence, b.Evidence[0]) },
		func(b *Bundle) { b.FinishedAt = b.Run.StartedAt.Add(-time.Second) },
		func(b *Bundle) { b.Outcome = "incomplete" },
		func(b *Bundle) { b.Answer = strings.Repeat("x", (16<<10)+1) },
	} {
		b := fixture()
		mutate(&b)
		raw, _ := json.Marshal(b)
		if _, err := Decode(strings.NewReader(string(raw))); err == nil {
			t.Fatal("invalid bundle accepted")
		}
	}
	if _, err := Decode(strings.NewReader(strings.Repeat(" ", MaxBundleBytes+1))); err == nil {
		t.Fatal("oversized bundle accepted")
	}
	if _, err := Decode(strings.NewReader(`{} {}`)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}

func TestEvidenceOnlyModeCannotPretendToContainModelOutput(t *testing.T) {
	b := fixture()
	b.Run.Mode = "evidence-only"
	b.Run.Provider, b.Run.ModelRequested, b.Answer = "", "", ""
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Bundle){func(b *Bundle) { b.Answer = "invented answer" }, func(b *Bundle) { b.Run.Provider = "ollama" }, func(b *Bundle) { b.Run.Mode = "unknown" }, func(b *Bundle) { b.Run.ResponseFormat = "structured-v1" }} {
		bad := b
		change(&bad)
		if bad.Validate() == nil {
			t.Fatal("invalid evidence-only bundle accepted")
		}
	}
}
