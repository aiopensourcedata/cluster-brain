package ai

import (
	"encoding/json"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func TestObservationsCiteOnlyReturnedFacts(t *testing.T) {
	e := []tools.Evidence{{ID: "E1", Tool: "resource_status", Data: json.RawMessage(`{"resource":{"id":"Pod/team/app","status":"Ready"}}`)}, {ID: "E2", Tool: "events", Data: json.RawMessage(`[{"type":"Warning","reason":"FailedScheduling"}]`)}}
	observed := Observations(e)
	if len(observed) != 2 || observed[0].EvidenceID != "E1" || observed[1].EvidenceID != "E2" {
		t.Fatal(observed)
	}
	if len(Observations([]tools.Evidence{{ID: "E3", Tool: "resource_status", Data: json.RawMessage(`{"status":"truncated"}`)}})) != 0 {
		t.Fatal("invented observation for missing status")
	}
}
