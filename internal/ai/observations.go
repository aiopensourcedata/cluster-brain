package ai

import (
	"encoding/json"
	"fmt"

	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

// Observation is derived by the platform, not attributed to generated prose.
// It states what a tool returned, with the exact evidence ID for verification.
type Observation struct {
	Text       string `json:"text"`
	EvidenceID string `json:"evidenceId"`
}

func Observations(evidence []tools.Evidence) []Observation {
	out := []Observation{}
	for _, e := range evidence {
		switch e.Tool {
		case "resource_status":
			var data struct {
				Resource inventory.Resource `json:"resource"`
			}
			if json.Unmarshal(e.Data, &data) == nil && data.Resource.Status != "" {
				out = append(out, Observation{Text: fmt.Sprintf("%s is reported as %s", data.Resource.ID, data.Resource.Status), EvidenceID: e.ID})
			}
		case "events":
			var events []inventory.Event
			if json.Unmarshal(e.Data, &events) == nil {
				count := 0
				for _, event := range events {
					if event.Type == "Warning" && count < 3 {
						out = append(out, Observation{Text: "Warning event reported: " + event.Reason, EvidenceID: e.ID})
						count++
					}
				}
			}
		}
	}
	return out
}
