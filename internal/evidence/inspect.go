package evidence

import (
	"encoding/json"
	"regexp"
	"sort"

	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
)

// Inspection is deliberately structural. Collection age says nothing about how
// recently an informer or upstream metrics source actually observed a resource.
type Inspection struct {
	RunMode                 string            `json:"runMode,omitempty"`
	Diagnosis               *DiagnosisSummary `json:"diagnosis,omitempty"`
	Retrieval               *Retrieval        `json:"retrieval,omitempty"`
	Assessment              Assessment        `json:"assessment"`
	RunID                   string            `json:"runId"`
	Outcome                 string            `json:"outcome"`
	EvidenceCount           int               `json:"evidenceCount"`
	CitationCount           int               `json:"citationCount"`
	UnknownCitations        []string          `json:"unknownCitations"`
	UncitedEvidence         []string          `json:"uncitedEvidence"`
	MissingIdentity         []string          `json:"missingIdentity"`
	MissingSource           []string          `json:"missingSource"`
	UnavailableEvidence     []string          `json:"unavailableEvidence"`
	TruncatedEvidence       []string          `json:"truncatedEvidence"`
	FutureCollectionTimes   []string          `json:"futureCollectionTimes"`
	MaxCollectionAgeSeconds float64           `json:"maxCollectionAgeSeconds"`
	Notice                  string            `json:"notice"`
}

type DiagnosisSummary struct {
	Disposition    string `json:"disposition"`
	Observations   int    `json:"observations"`
	PossibleCauses int    `json:"possibleCauses"`
	NextChecks     int    `json:"nextChecks"`
	Notice         string `json:"notice"`
}

var citations = regexp.MustCompile(`\[(E[0-9]+)\]`)

func Inspect(b Bundle) (Inspection, error) {
	return InspectWithPolicy(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
}

func InspectWithPolicy(b Bundle, policy AssessmentPolicy) (Inspection, error) {
	if err := b.Validate(); err != nil {
		return Inspection{}, err
	}
	r := Inspection{RunID: b.Run.ID, Outcome: b.Outcome, EvidenceCount: len(b.Evidence),
		UnknownCitations: []string{}, UncitedEvidence: []string{}, MissingIdentity: []string{}, MissingSource: []string{},
		UnavailableEvidence: []string{}, TruncatedEvidence: []string{}, FutureCollectionTimes: []string{},
		Notice: "Structural checks only: valid citations do not establish semantic support. Collection age is not source freshness. Resource versions are opaque; records are not atomic cluster snapshots."}
	known, cited, unknown := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range b.Evidence {
		known[e.ID] = true
	}
	for _, ref := range citations.FindAllStringSubmatch(b.Answer, -1) {
		r.CitationCount++
		cited[ref[1]] = true
		if !known[ref[1]] {
			unknown[ref[1]] = true
		}
	}
	for id := range unknown {
		r.UnknownCitations = append(r.UnknownCitations, id)
	}
	sort.Strings(r.UnknownCitations)
	for _, e := range b.Evidence {
		if !cited[e.ID] {
			r.UncitedEvidence = append(r.UncitedEvidence, e.ID)
		}
		if e.UID == "" || e.Version == "" {
			r.MissingIdentity = append(r.MissingIdentity, e.ID)
		}
		if e.Source == "" {
			r.MissingSource = append(r.MissingSource, e.ID)
		}
		var state struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(e.Data, &state)
		switch state.Status {
		case "unavailable":
			r.UnavailableEvidence = append(r.UnavailableEvidence, e.ID)
		case "truncated":
			r.TruncatedEvidence = append(r.TruncatedEvidence, e.ID)
		}
		age := b.FinishedAt.Sub(e.CollectedAt).Seconds()
		if age < 0 {
			r.FutureCollectionTimes = append(r.FutureCollectionTimes, e.ID)
		} else {
			r.MaxCollectionAgeSeconds = max(r.MaxCollectionAgeSeconds, age)
		}
	}
	assessment, err := Assess(b, policy)
	if err != nil {
		return Inspection{}, err
	}
	r.Assessment = assessment
	r.RunMode = b.Run.Mode
	r.Retrieval = b.Retrieval
	if b.Diagnosis != nil {
		r.Diagnosis = &DiagnosisSummary{Disposition: b.Diagnosis.Disposition, Observations: len(b.Diagnosis.Observations), PossibleCauses: len(b.Diagnosis.PossibleCauses), NextChecks: len(b.Diagnosis.NextChecks), Notice: diagnosis.ValidationNotice}
	}
	return r, nil
}
