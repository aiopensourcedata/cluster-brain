package evidence

import (
	"encoding/json"
	"strings"
	"testing"
)

func retrievalBundle() Bundle {
	b := fixture()
	data, _ := json.Marshal(b.Evidence)
	entry, _ := json.Marshal(b.Evidence[0])
	b.Run.RetrievalStrategy = "status-first-v1"
	b.Retrieval = &Retrieval{Strategy: "status-first-v1", ByteBudget: 4096, MaxToolCalls: 1, PlannedCalls: 1, AttemptedCalls: 1, EvidenceBytes: len(data), ReturnedBytes: len(entry), StopReason: "completed", Records: []RetrievalRecord{{Attempted: true, Tool: "resource_status", Target: b.Run.Target, SelectionReason: "selected_tool", Outcome: "included", EvidenceID: "E1", ReturnedBytes: len(entry), IncludedBytes: len(entry)}}}
	return b
}

func TestRetrievalReportCaptureAndOfflineInspection(t *testing.T) {
	b := retrievalBundle()
	s := frame("run", b.Run) + frame("evidence", b.Evidence[0]) + frame("retrieval", b.Retrieval) + frame("done", map[string]any{"finishedAt": b.FinishedAt})
	captured, err := Capture(strings.NewReader(s))
	if err != nil || captured.Retrieval == nil || captured.Retrieval.AttemptedCalls != 1 {
		t.Fatal(captured, err)
	}
	raw, _ := json.MarshalIndent(captured, "", "  ")
	decoded, err := Decode(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Inspect(decoded)
	if err != nil || report.Retrieval == nil || report.Retrieval.EvidenceBytes != b.Retrieval.EvidenceBytes {
		t.Fatal(report, err)
	}
	if _, err := Capture(strings.NewReader(frame("retrieval", b.Retrieval) + s)); err == nil {
		t.Fatal("duplicate report accepted")
	}
}

func TestRetrievalValidationRejectsInconsistentAccounting(t *testing.T) {
	for _, mutate := range []func(*Bundle){
		func(b *Bundle) { b.Retrieval.EvidenceBytes++ },
		func(b *Bundle) { b.Retrieval.AttemptedCalls++ },
		func(b *Bundle) { b.Retrieval.ReturnedBytes++ },
		func(b *Bundle) { b.Retrieval.Strategy = "different" },
		func(b *Bundle) { b.Retrieval.Records[0].EvidenceID = "E999" },
		func(b *Bundle) { b.Retrieval.Records[0].IncludedBytes++ },
		func(b *Bundle) { b.Retrieval.Records[0].Attempted = false },
		func(b *Bundle) { b.Retrieval.Records[0].ElapsedMillis = -1 },
		func(b *Bundle) { b.Retrieval.Records[0].Outcome = "invented" },
		func(b *Bundle) { b.Retrieval.Records = append(b.Retrieval.Records, b.Retrieval.Records[0]) },
	} {
		b := retrievalBundle()
		mutate(&b)
		if b.Validate() == nil {
			t.Fatal("invalid report accepted", b.Retrieval)
		}
	}
	// Legacy bundles are still valid and do not invent collection measurements.
	if _, err := Inspect(fixture()); err != nil {
		t.Fatal(err)
	}
}
