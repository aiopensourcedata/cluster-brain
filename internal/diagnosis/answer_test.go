package diagnosis

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func fixture() (Answer, []tools.Evidence) {
	a := Answer{SchemaVersion: SchemaVersion, Disposition: "assessment", Observations: []Observation{{ID: "O1", Text: "Pod is Pending", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []Cause{{ID: "C1", Text: "Scheduling constraints may block placement", SupportingEvidenceIDs: []string{"E2"}, ConflictingEvidenceIDs: []string{}, Uncertainty: "Other scheduler conditions may contribute"}}, Uncertainty: []string{"Inventory may be stale"}, NextChecks: []NextCheck{{Text: "Review current scheduler events", EvidenceIDs: []string{"E2"}, ScopeRequirement: "current"}}}
	e := []tools.Evidence{{ID: "E1", Tool: "resource_status", Data: json.RawMessage(`{"resource":{"status":"Pending"}}`)}, {ID: "E2", Tool: "events", Data: json.RawMessage(`[{"reason":"FailedScheduling"}]`)}}
	return a, e
}

func TestDecodeRendersTypedReferencesAndRedactsDecodedFields(t *testing.T) {
	a, e := fixture()
	a.Observations[0].Text += " literal-credential"
	a.PossibleCauses[0].Uncertainty += " password=private-value"
	a.NextChecks[0].Text += " <script>alert(1)</script>"
	raw, _ := json.Marshal(a)
	got, err := Decode(raw, e, "literal-credential")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(got)
	for _, secret := range []string{"literal-credential", "private-value"} {
		if strings.Contains(string(encoded), secret) || strings.Contains(got.Render(), secret) {
			t.Fatal("redaction leak")
		}
	}
	if !strings.Contains(got.Render(), "[E1]") || !strings.Contains(got.Render(), "[E2]") || !strings.Contains(got.Render(), "not executed") {
		t.Fatal(got.Render())
	}
	if got.NextChecks[0].ScopeRequirement != "current" {
		t.Fatal("lost suggestion scope")
	}
}

func TestAbstentionAllowsNoClaimsAndNoInventedEvidence(t *testing.T) {
	a := Answer{SchemaVersion: SchemaVersion, Disposition: "abstained", AbstentionReason: "No usable data", Observations: []Observation{}, PossibleCauses: []Cause{}, Uncertainty: []string{"Source unavailable"}, NextChecks: []NextCheck{{Text: "Review additional dependencies", EvidenceIDs: []string{}, ScopeRequirement: "additional"}}}
	raw, _ := json.Marshal(a)
	got, err := Decode(raw, nil)
	if err != nil || !strings.Contains(got.Render(), "Diagnosis withheld") {
		t.Fatal(got, err)
	}
}

func TestAssessmentRequirementsRemainStrictAndErrorsDoNotExposeModelText(t *testing.T) {
	for _, tc := range []struct {
		name, reason, want string
		empty              bool
	}{
		{"no observations", "", "assessment requires at least one evidence-backed observation", true},
		{"contradictory abstention reason", "private-model-reason", "assessment must omit abstentionReason; record limitations in uncertainty", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, e := fixture()
			if tc.empty {
				a.Observations = []Observation{}
			}
			a.AbstentionReason = tc.reason
			raw, _ := json.Marshal(a)
			if _, err := Decode(raw, e); err == nil || err.Error() != tc.want || strings.Contains(err.Error(), "private-model-reason") {
				t.Fatal(err)
			}
		})
	}
}

func TestRejectsUnsupportedClaimsAndMalformedContracts(t *testing.T) {
	for _, change := range []func(*Answer){
		func(a *Answer) { a.SchemaVersion = "unknown" },
		func(a *Answer) { a.Disposition = "executed" },
		func(a *Answer) { a.Observations = nil },
		func(a *Answer) { a.Observations = []Observation{} },
		func(a *Answer) { a.Uncertainty = []string{} },
		func(a *Answer) { a.Observations[0].EvidenceIDs = []string{"E999"} },
		func(a *Answer) { a.Observations[0].EvidenceIDs = []string{"E1", "E1"} },
		func(a *Answer) { a.Observations[0].Text = "Claim [E999]" },
		func(a *Answer) { a.Observations[0].Text = strings.Repeat("x", 513) },
		func(a *Answer) { a.Observations = append(a.Observations, a.Observations[0]) },
		func(a *Answer) { a.PossibleCauses[0].Uncertainty = "" },
		func(a *Answer) { a.PossibleCauses[0].SupportingEvidenceIDs = []string{} },
		func(a *Answer) { a.PossibleCauses[0].ConflictingEvidenceIDs = []string{"E2"} },
		func(a *Answer) { a.PossibleCauses[0].ConflictingEvidenceIDs = nil },
		func(a *Answer) { a.NextChecks[0].ScopeRequirement = "approved" },
		func(a *Answer) { a.Disposition = "abstained"; a.AbstentionReason = "Missing data" },
	} {
		a, e := fixture()
		change(&a)
		raw, _ := json.Marshal(a)
		if _, err := Decode(raw, e); err == nil {
			t.Fatal("invalid diagnosis accepted", string(raw))
		}
	}
}

func TestUnavailableDataCanDescribeMissingInformationButCannotSupportCauses(t *testing.T) {
	for _, status := range []string{"unavailable", "disabled", "not_applicable", "truncated"} {
		a, e := fixture()
		e[1].Data = json.RawMessage(`{"status":"` + status + `"}`)
		raw, _ := json.Marshal(a)
		if _, err := Decode(raw, e); err == nil {
			t.Fatal("missing data used as causal support", status)
		}
		a.PossibleCauses = []Cause{}
		a.Observations[0] = Observation{ID: "O1", Text: "Requested source is unavailable", EvidenceIDs: []string{"E2"}}
		raw, _ = json.Marshal(a)
		if _, err := Decode(raw, e); err != nil {
			t.Fatal("rejected honest missing-data observation", err)
		}
	}
}

func TestStrictJSONRejectsDuplicatesUnknownFieldsAndTrailingOrOversizedOutput(t *testing.T) {
	a, e := fixture()
	raw, _ := json.Marshal(a)
	for _, bad := range []string{
		"```json\n" + string(raw) + "\n```", string(raw) + " {}", "null", "[]",
		strings.Replace(string(raw), `"disposition":"assessment"`, `"disposition":"abstained","disposition":"assessment"`, 1),
		strings.Replace(string(raw), `"text":"Pod is Pending"`, `"text":"hidden","te\u0078t":"Pod is Pending"`, 1),
		strings.Replace(string(raw), `"disposition":"assessment"`, `"disposition":"abstained","Disposition":"assessment"`, 1),
		strings.Replace(string(raw), `"observations":`, `"Observations":`, 1),
		strings.Replace(string(raw), `"evidenceIds":`, `"EvidenceIds":`, 1),
		strings.TrimSuffix(string(raw), "}") + `,"private-field-value":"hidden"}`,
		strings.Repeat(" ", MaxBytes+1), strings.Repeat("[", 20) + strings.Repeat("]", 20),
	} {
		_, err := Decode([]byte(bad), e)
		if err == nil {
			t.Fatal("invalid JSON accepted")
		}
		if strings.Contains(err.Error(), "private-field-value") || strings.Contains(err.Error(), "hidden") {
			t.Fatal("error exposed untrusted output", err)
		}
	}
}
