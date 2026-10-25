package evidence

import (
	"encoding/json"
	"errors"

	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const MaxRetrievalRecords = 128

// Retrieval describes collection, not model token usage or upstream wire bytes.
// Byte counts use sanitized JSON evidence, including its provenance metadata.
type Retrieval struct {
	Strategy       string            `json:"strategy"`
	ByteBudget     int               `json:"byteBudget"`
	MaxToolCalls   int               `json:"maxToolCalls"`
	PlannedCalls   int               `json:"plannedCalls"`
	AttemptedCalls int               `json:"attemptedCalls"`
	EvidenceBytes  int               `json:"evidenceBytes"`
	ReturnedBytes  int               `json:"returnedBytes"`
	ElapsedMillis  int64             `json:"elapsedMillis"`
	StopReason     string            `json:"stopReason"`
	Records        []RetrievalRecord `json:"records"`
}

type RetrievalRecord struct {
	Attempted       bool         `json:"attempted"`
	Tool            string       `json:"tool"`
	Target          tools.Target `json:"target"`
	SelectionReason string       `json:"selectionReason"`
	Outcome         string       `json:"outcome"`
	OmissionReason  string       `json:"omissionReason,omitempty"`
	ErrorCode       string       `json:"errorCode,omitempty"`
	EvidenceID      string       `json:"evidenceId,omitempty"`
	ReturnedBytes   int          `json:"returnedBytes"`
	IncludedBytes   int          `json:"includedBytes"`
	ElapsedMillis   int64        `json:"elapsedMillis"`
}

func (b Bundle) validateRetrieval(known map[string]bool) error {
	r := b.Retrieval
	if r == nil {
		return nil
	}
	if r.Strategy == "" || r.ByteBudget < 512 || r.ByteBudget > 32768 || r.MaxToolCalls < 1 || r.MaxToolCalls > 23 || r.PlannedCalls < 0 || r.PlannedCalls > MaxRetrievalRecords || len(r.Records) > r.PlannedCalls || r.AttemptedCalls < 0 || r.AttemptedCalls > r.MaxToolCalls || r.ElapsedMillis < 0 || r.ReturnedBytes < 0 || r.StopReason == "" {
		return errors.New("invalid retrieval summary")
	}
	if b.Run.RetrievalStrategy != "" && b.Run.RetrievalStrategy != r.Strategy {
		return errors.New("run strategy does not match retrieval report")
	}
	raw, _ := json.Marshal(b.Evidence)
	if r.EvidenceBytes != len(raw) || r.EvidenceBytes > r.ByteBudget {
		return errors.New("retrieval evidence byte accounting does not match the bundle")
	}
	attempts, returned := 0, 0
	sizes := map[string]int{}
	for _, entry := range b.Evidence {
		raw, _ := json.Marshal(entry)
		sizes[entry.ID] = len(raw)
	}
	referenced := map[string]bool{}
	for _, record := range r.Records {
		switch record.Outcome {
		case "included", "failed", "truncated", "omitted", "cancelled":
		default:
			return errors.New("unknown retrieval outcome")
		}
		if record.ReturnedBytes < 0 || record.IncludedBytes < 0 || record.ElapsedMillis < 0 {
			return errors.New("negative retrieval measurement")
		}
		if record.Attempted {
			attempts++
		}
		returned += record.ReturnedBytes
		if record.EvidenceID != "" && !known[record.EvidenceID] {
			return errors.New("retrieval record cites unknown evidence")
		}
		if record.EvidenceID != "" {
			if referenced[record.EvidenceID] || sizes[record.EvidenceID] != record.IncludedBytes {
				return errors.New("invalid retrieval evidence accounting")
			}
			referenced[record.EvidenceID] = true
		} else if record.IncludedBytes != 0 {
			return errors.New("included bytes have no evidence reference")
		}
		if !record.Attempted && record.Outcome != "omitted" {
			return errors.New("unattempted tool must be omitted")
		}
		if !record.Attempted && (record.ReturnedBytes != 0 || record.IncludedBytes != 0 || record.EvidenceID != "") {
			return errors.New("unattempted tool has returned evidence")
		}
	}
	if attempts != r.AttemptedCalls || returned != r.ReturnedBytes {
		return errors.New("retrieval attempt accounting does not match records")
	}
	return nil
}
