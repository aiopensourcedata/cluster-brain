package diagnosis

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestShapeDiagnosticsDistinguishTypesAndNeverCopyModelKeys(t *testing.T) {
	a, e := fixture()
	raw, _ := json.Marshal(a)
	for _, tc := range []struct{ name, old, replacement, code, path, expected, actual string }{
		{"cause array", "\"uncertainty\":\"Other scheduler conditions may contribute\"", "\"uncertainty\":[\"private-value\"]", "type_mismatch", "$.possibleCauses[].uncertainty", "string", "array"},
		{"top string", "\"uncertainty\":[\"Inventory may be stale\"]", "\"uncertainty\":\"private-value\"", "type_mismatch", "$.uncertainty", "array", "string"},
		{"unknown cause key", "\"text\":\"Scheduling constraints may block placement\"", "\"private-key\":\"private-value\"", "unknown_field", "$.possibleCauses[]", "", ""},
		{"alias", "\"observations\":", "\"Observations\":", "unknown_field", "$", "", ""},
		{"null list", "\"conflictingEvidenceIds\":[]", "\"conflictingEvidenceIds\":null", "type_mismatch", "$.possibleCauses[].conflictingEvidenceIds", "array", "null"},
		{"reference type", "\"supportingEvidenceIds\":[\"E2\"]", "\"supportingEvidenceIds\":[123]", "type_mismatch", "$.possibleCauses[].supportingEvidenceIds[]", "string", "number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := strings.Replace(string(raw), tc.old, tc.replacement, 1)
			if bad == string(raw) {
				t.Fatal("fixture did not mutate")
			}
			_, err := Decode([]byte(bad), e)
			d := ShapeDetails(err)
			if err == nil || d == nil || !d.Valid() || d.Code != tc.code || d.Path != tc.path || d.Expected != tc.expected || d.Actual != tc.actual {
				t.Fatal(err, d)
			}
			encoded, _ := json.Marshal(d)
			if strings.Contains(err.Error(), "private") || strings.Contains(string(encoded), "private") {
				t.Fatal("untrusted text in diagnostic")
			}
		})
	}
	// A type error stays a rejection; arrays are never coerced into cause strings.
	if _, err := Decode(raw, e); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnosticMetadataRejectsArbitraryPathsAndCategories(t *testing.T) {
	for _, d := range []ShapeDiagnostic{
		{Code: "unknown_field", Path: "$.private-key"},
		{Code: "type_mismatch", Path: "$.uncertainty", Expected: "array", Actual: "private-value"},
		{Code: "type_mismatch", Path: "$.uncertainty", Expected: "string", Actual: "array"},
		{Code: "unknown_field", Path: "$", Actual: "string"},
		{Code: "private-code", Path: "$"},
	} {
		if d.Valid() {
			t.Fatal("unsafe metadata accepted", d)
		}
	}
}
