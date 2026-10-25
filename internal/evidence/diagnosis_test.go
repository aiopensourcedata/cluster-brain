package evidence

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
)

func structuredBundle() Bundle {
	b := fixture()
	b.Run.ResponseFormat = "structured-v1"
	b.Diagnosis = &diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Pod is Pending", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"Cause unknown"}, NextChecks: []diagnosis.NextCheck{}}
	b.Answer = b.Diagnosis.Render()
	return b
}
func TestStructuredBundleRoundTripAndStrictImport(t *testing.T) {
	b := structuredBundle()
	raw, _ := json.MarshalIndent(b, "", "  ")
	got, err := Decode(strings.NewReader(string(raw)))
	if err != nil || got.Diagnosis == nil || got.Answer != got.Diagnosis.Render() {
		t.Fatal(got, err)
	}
	// Unknown fields inside a diagnosis are rejected on import as on live output.
	doc := map[string]any{}
	_ = json.Unmarshal(raw, &doc)
	doc["diagnosis"].(map[string]any)["command"] = "forbidden extra field"
	raw, _ = json.Marshal(doc)
	if _, err := Decode(strings.NewReader(string(raw))); err == nil {
		t.Fatal("unknown diagnosis field accepted on import")
	}
}
func TestStructuredBundleRequiresMatchingFormatReferencesAndProjection(t *testing.T) {
	for _, change := range []func(*Bundle){
		func(b *Bundle) { b.Answer = "different text" },
		func(b *Bundle) { b.Diagnosis = nil },
		func(b *Bundle) { b.Run.ResponseFormat = "text" },
		func(b *Bundle) { b.Diagnosis.Observations[0].EvidenceIDs = []string{"E999"} },
	} {
		b := structuredBundle()
		change(&b)
		if b.Validate() == nil {
			t.Fatal("invalid structured bundle accepted")
		}
	}
	b := fixture()
	b.Run.ResponseFormat = "structured-v1"
	b.Outcome, b.Failure = "failed", "Invalid structured output"
	if b.Validate() != nil {
		t.Fatal("failed run cannot retain evidence without a diagnosis")
	}
}
func TestCaptureRejectsDuplicateStructuredAnswers(t *testing.T) {
	b := structuredBundle()
	s := frame("run", b.Run) + frame("evidence", b.Evidence[0]) + frame("diagnosis", b.Diagnosis) + frame("diagnosis", b.Diagnosis) + frame("done", map[string]any{"finishedAt": b.FinishedAt})
	if _, err := Capture(strings.NewReader(s)); err == nil {
		t.Fatal("duplicate diagnosis accepted")
	}
}
