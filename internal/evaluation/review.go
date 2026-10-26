package evaluation

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
)

const ReviewSchema = "cluster-brain/claim-review/v1"

type ClaimReview struct {
	ID                     string   `json:"id"`
	Kind                   string   `json:"kind"`
	Text                   string   `json:"text"`
	CitedEvidenceIDs       []string `json:"citedEvidenceIds"`
	SupportingEvidenceIDs  []string `json:"supportingEvidenceIds"`
	ConflictingEvidenceIDs []string `json:"conflictingEvidenceIds"`
	Uncertainty            string   `json:"uncertainty,omitempty"`
	Verdict                string   `json:"verdict"`
	CheckedEvidenceIDs     []string `json:"checkedEvidenceIds"`
	Rationale              string   `json:"rationale"`
}

type AttemptReview struct {
	AttemptID        string        `json:"attemptId"`
	SourceSHA256     string        `json:"sourceSha256"`
	InputSHA256      string        `json:"inputSha256"`
	Files            []string      `json:"files"`
	Disposition      string        `json:"disposition"`
	AbstentionReason string        `json:"abstentionReason,omitempty"`
	Uncertainty      []string      `json:"uncertainty"`
	Claims           []ClaimReview `json:"claims"`
}

type ReviewDocument struct {
	SchemaVersion string          `json:"schemaVersion"`
	Reviewer      string          `json:"reviewer"`
	ReviewedAt    *time.Time      `json:"reviewedAt"`
	Attempts      []AttemptReview `json:"attempts"`
}

type ReviewerSummary struct {
	Reviewer  string         `json:"reviewer"`
	Judgments int            `json:"judgments"`
	Reviewed  int            `json:"reviewed"`
	Verdicts  map[string]int `json:"verdicts"`
}

type ReviewSummary struct {
	AvailableClaims      int               `json:"availableClaims"`
	UniqueReviewedClaims int               `json:"uniqueReviewedClaims"`
	Disagreements        int               `json:"disagreements"`
	Reviewers            []ReviewerSummary `json:"reviewers"`
	Notice               string            `json:"notice"`
}

func claims(l loaded) []ClaimReview {
	out := []ClaimReview{}
	if l.answer == nil {
		return out
	}
	for _, o := range l.answer.Observations {
		out = append(out, ClaimReview{ID: o.ID, Kind: "observation", Text: o.Text, CitedEvidenceIDs: append([]string{}, o.EvidenceIDs...), SupportingEvidenceIDs: []string{}, ConflictingEvidenceIDs: []string{}, Verdict: "unreviewed", CheckedEvidenceIDs: []string{}})
	}
	for _, c := range l.answer.PossibleCauses {
		refs := append(append([]string{}, c.SupportingEvidenceIDs...), c.ConflictingEvidenceIDs...)
		out = append(out, ClaimReview{ID: c.ID, Kind: "possible_cause", Text: c.Text, CitedEvidenceIDs: refs, SupportingEvidenceIDs: append([]string{}, c.SupportingEvidenceIDs...), ConflictingEvidenceIDs: append([]string{}, c.ConflictingEvidenceIDs...), Uncertainty: c.Uncertainty, Verdict: "unreviewed", CheckedEvidenceIDs: []string{}})
	}
	return out
}

// Template deliberately makes no semantic judgments. It includes generated
// claims, so it is private operational data, not a public summary by default.
func (d Dataset) Template(cohort string) (ReviewDocument, error) {
	doc := ReviewDocument{SchemaVersion: ReviewSchema, Attempts: []AttemptReview{}}
	if len(d.Report.Rejected) > 0 {
		return doc, errors.New("resolve rejected artifacts before generating a review template")
	}
	if cohort != "" {
		found := false
		for _, c := range d.Report.Cohorts {
			found = found || c.ID == cohort
		}
		if !found {
			return doc, errors.New("unknown cohort ID")
		}
	}
	for _, a := range d.Report.Attempts {
		if a.Outcome != "complete" || cohort != "" && a.CohortID != cohort {
			continue
		}
		l := d.records[a.ID]
		doc.Attempts = append(doc.Attempts, AttemptReview{AttemptID: a.ID, SourceSHA256: a.SourceSHA256, InputSHA256: a.InputSHA256, Files: append([]string{}, a.Files...), Disposition: l.answer.Disposition, AbstentionReason: l.answer.AbstentionReason, Uncertainty: append([]string{}, l.answer.Uncertainty...), Claims: claims(l)})
	}
	return doc, nil
}

func DecodeReviews(raw []byte) (ReviewDocument, error) {
	var doc ReviewDocument
	if len(raw) > evidence.MaxBundleBytes || jsoncheck.Unique(raw, 16) != nil || !exactObject(raw, reflect.TypeOf(doc)) {
		return doc, errors.New("invalid, ambiguous or oversized claim-review JSON")
	}
	var envelope struct {
		Attempts []json.RawMessage `json:"attempts"`
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return doc, errors.New("invalid review document")
	}
	for _, attempt := range envelope.Attempts {
		if !exactObject(attempt, reflect.TypeOf(AttemptReview{})) {
			return doc, errors.New("unknown or differently cased attempt-review fields")
		}
		var nested struct {
			Claims []json.RawMessage `json:"claims"`
		}
		if json.Unmarshal(attempt, &nested) != nil {
			return doc, errors.New("invalid review claims")
		}
		for _, claim := range nested.Claims {
			if !exactObject(claim, reflect.TypeOf(ClaimReview{})) {
				return doc, errors.New("unknown or differently cased claim-review fields")
			}
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&doc) != nil || doc.SchemaVersion != ReviewSchema || doc.Attempts == nil || len(doc.Attempts) > MaxFiles {
		return doc, errors.New("unsupported or invalid claim-review document")
	}
	return doc, nil
}

func (d *Dataset) ApplyReviews(documents []ReviewDocument) error {
	if len(documents) > 8 {
		return errors.New("at most eight review documents are supported")
	}
	summary := ReviewSummary{Reviewers: []ReviewerSummary{}, Notice: "Human-provided claim judgments, not authenticated reviewer identities or automatic correctness scores. Raters remain separate; disagreements require adjudication. Missing reviews are not treated as support. Zero disagreements with no or single-reviewer coverage do not establish agreement. These labels assess claim support, not case-level diagnosis accuracy or remediation success."}
	for _, l := range d.records {
		summary.AvailableClaims += len(claims(l))
	}
	people := map[string]*ReviewerSummary{}
	seenAttempts := map[string]bool{}
	reviewed := map[string]map[string]bool{}
	for _, doc := range documents {
		if doc.SchemaVersion != ReviewSchema || doc.Attempts == nil || len(doc.Attempts) > MaxFiles || len(doc.Reviewer) > 100 || sanitize.Text(doc.Reviewer) != doc.Reviewer {
			return errors.New("invalid reviewer identifier or schema")
		}
		person := people[doc.Reviewer]
		if person == nil {
			person = &ReviewerSummary{Reviewer: doc.Reviewer, Verdicts: map[string]int{}}
			people[doc.Reviewer] = person
		}
		for _, a := range doc.Attempts {
			key := doc.Reviewer + "/" + a.AttemptID
			if seenAttempts[key] {
				return errors.New("duplicate review for the same reviewer and attempt")
			}
			seenAttempts[key] = true
			l, ok := d.records[a.AttemptID]
			if !ok || l.answer == nil || a.SourceSHA256 != l.attempt.SourceSHA256 || a.InputSHA256 != l.attempt.InputSHA256 {
				return errors.New("review references a missing, failed or changed attempt")
			}
			if a.Disposition != l.answer.Disposition || a.AbstentionReason != l.answer.AbstentionReason || !reflect.DeepEqual(a.Uncertainty, l.answer.Uncertainty) {
				return errors.New("review changed interpretation disposition or uncertainty")
			}
			expected := map[string]ClaimReview{}
			for _, c := range claims(l) {
				expected[c.ID] = c
			}
			if len(a.Claims) != len(expected) {
				return errors.New("review must retain all claims for each included attempt")
			}
			known := map[string]bool{}
			for _, e := range l.input.Evidence {
				known[e.ID] = true
			}
			seen := map[string]bool{}
			for _, c := range a.Claims {
				original, ok := expected[c.ID]
				if !ok || seen[c.ID] || original.Text != c.Text || original.Kind != c.Kind || original.Uncertainty != c.Uncertainty || !reflect.DeepEqual(original.CitedEvidenceIDs, c.CitedEvidenceIDs) || !reflect.DeepEqual(original.SupportingEvidenceIDs, c.SupportingEvidenceIDs) || !reflect.DeepEqual(original.ConflictingEvidenceIDs, c.ConflictingEvidenceIDs) {
					return errors.New("review changed claim identity, text, uncertainty or citations")
				}
				seen[c.ID] = true
				if c.CheckedEvidenceIDs == nil || len(c.CheckedEvidenceIDs) > 24 || len(c.Rationale) > 2048 {
					return errors.New("invalid review evidence or rationale bounds")
				}
				checked := map[string]bool{}
				for _, id := range c.CheckedEvidenceIDs {
					if !known[id] || checked[id] {
						return errors.New("unknown or duplicate reviewed evidence ID")
					}
					checked[id] = true
				}
				person.Judgments++
				if c.Verdict == "unreviewed" {
					if c.Rationale != "" || len(c.CheckedEvidenceIDs) > 0 {
						return errors.New("unreviewed claims must leave rationale and checked evidence empty")
					}
					person.Verdicts[c.Verdict]++
					continue
				}
				switch c.Verdict {
				case "supported", "partially_supported", "unsupported", "contradicted", "unverifiable":
				default:
					return errors.New("unknown claim-review verdict")
				}
				if strings.TrimSpace(doc.Reviewer) == "" || doc.ReviewedAt == nil || doc.ReviewedAt.Before(l.attempt.FinishedAt) || len(c.CheckedEvidenceIDs) == 0 || strings.TrimSpace(c.Rationale) == "" {
					return errors.New("completed judgments require reviewer, timestamp, checked evidence and rationale")
				}
				person.Reviewed++
				person.Verdicts[c.Verdict]++
				claimID := a.AttemptID + "/" + c.ID
				if reviewed[claimID] == nil {
					reviewed[claimID] = map[string]bool{}
				}
				reviewed[claimID][c.Verdict] = true
			}
		}
	}
	summary.UniqueReviewedClaims = len(reviewed)
	for _, verdicts := range reviewed {
		if len(verdicts) > 1 {
			summary.Disagreements++
		}
	}
	for _, person := range people {
		summary.Reviewers = append(summary.Reviewers, *person)
	}
	sort.Slice(summary.Reviewers, func(i, j int) bool { return summary.Reviewers[i].Reviewer < summary.Reviewers[j].Reviewer })
	d.Report.Reviews = &summary
	return nil
}
