package evaluation

import (
	"context"
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"strings"
	"testing"
	"time"
)

func reviewDataset(t *testing.T) Dataset {
	t.Helper()
	dir := t.TempDir()
	save(t, dir, "one.json", fixture("one", 1, true, 1024))
	save(t, dir, "two.json", fixture("two", 2, true, 4096))
	save(t, dir, "failed.json", fixture("three", 3, false, 4096))
	d, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func reviewedTemplate(t *testing.T, d Dataset, name, verdict string) ReviewDocument {
	t.Helper()
	doc, err := d.Template("")
	if err != nil {
		t.Fatal(err)
	}
	doc.Reviewer = name
	at := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	doc.ReviewedAt = &at
	c := &doc.Attempts[0].Claims[0]
	c.Verdict = verdict
	c.CheckedEvidenceIDs = []string{"E1"}
	c.Rationale = "Reviewer checked the cited status field."
	return doc
}

func TestReviewTemplateHasNoPreassignedJudgmentsAndPreservesInterpretation(t *testing.T) {
	d := reviewDataset(t)
	doc, err := d.Template("")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Reviewer != "" || doc.ReviewedAt != nil || len(doc.Attempts) != 2 {
		t.Fatal(doc)
	}
	for _, a := range doc.Attempts {
		if a.Disposition != "assessment" || len(a.Uncertainty) == 0 {
			t.Fatal("model qualifications lost")
		}
		for _, c := range a.Claims {
			if c.Verdict != "unreviewed" || c.Rationale != "" || len(c.CheckedEvidenceIDs) != 0 {
				t.Fatal("judgment invented")
			}
		}
	}
	raw, _ := json.Marshal(doc)
	decoded, err := DecodeReviews(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.ApplyReviews([]ReviewDocument{decoded}); err != nil {
		t.Fatal(err)
	}
	if d.Report.Reviews.AvailableClaims != 2 || d.Report.Reviews.UniqueReviewedClaims != 0 {
		t.Fatal(d.Report.Reviews)
	}
	encoded, _ := json.Marshal(d.Report)
	if strings.Contains(string(encoded), "provider-private") {
		t.Fatal("claim content leaked into summary")
	}
	// Templates must not alias the original reference arrays in memory.
	doc.Attempts[0].Claims[0].CitedEvidenceIDs[0] = "E999"
	if err := d.ApplyReviews([]ReviewDocument{doc}); err == nil {
		t.Fatal("template mutation changed the trusted source")
	}
}

func TestIndependentReviewerDisagreementIsPreserved(t *testing.T) {
	d := reviewDataset(t)
	a := reviewedTemplate(t, d, "reviewer-a", "supported")
	b := reviewedTemplate(t, d, "reviewer-b", "unsupported")
	if err := d.ApplyReviews([]ReviewDocument{a, b}); err != nil {
		t.Fatal(err)
	}
	r := d.Report.Reviews
	if r.UniqueReviewedClaims != 1 || r.Disagreements != 1 || len(r.Reviewers) != 2 || r.Reviewers[0].Verdicts["supported"] != 1 || r.Reviewers[1].Verdicts["unsupported"] != 1 {
		t.Fatal(r)
	}
	if err := d.ApplyReviews([]ReviewDocument{a, a}); err == nil {
		t.Fatal("same reviewer counted twice")
	}
}

func TestReviewRejectsChangedClaimsMissingJudgmentsAndUnknownEvidence(t *testing.T) {
	for _, name := range []string{"claim text", "citation", "uncertainty", "missing claim", "source", "reviewer", "timestamp", "unknown checked evidence", "rationale", "unknown verdict", "unreviewed opinion"} {
		t.Run(name, func(t *testing.T) {
			d := reviewDataset(t)
			doc := reviewedTemplate(t, d, "reviewer", "supported")
			a := &doc.Attempts[0]
			c := &a.Claims[0]
			switch name {
			case "claim text":
				c.Text = "Changed interpretation"
			case "citation":
				c.CitedEvidenceIDs = []string{"E999"}
			case "uncertainty":
				a.Uncertainty = []string{"Changed qualification"}
			case "missing claim":
				a.Claims = []ClaimReview{}
			case "source":
				a.SourceSHA256 = strings.Repeat("f", 64)
			case "reviewer":
				doc.Reviewer = ""
			case "timestamp":
				doc.ReviewedAt = nil
			case "unknown checked evidence":
				c.CheckedEvidenceIDs = []string{"E999"}
			case "rationale":
				c.Rationale = ""
			case "unknown verdict":
				c.Verdict = "correct"
			case "unreviewed opinion":
				c.Verdict = "unreviewed"
			}
			if err := d.ApplyReviews([]ReviewDocument{doc}); err == nil {
				t.Fatal("invalid review accepted", name)
			}
		})
	}
}

func TestReviewsBindToOriginalOutputAndSelectedCohort(t *testing.T) {
	dir := t.TempDir()
	a := fixture("one", 1, true, 4096)
	save(t, dir, "a.json", a)
	d, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	doc := reviewedTemplate(t, d, "reviewer", "supported")
	a.Diagnosis.Observations[0].Text = "Different claim"
	save(t, dir, "a.json", a)
	changed, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := changed.ApplyReviews([]ReviewDocument{doc}); err == nil {
		t.Fatal("stale annotation applied to changed answer")
	}
	if _, err := d.Template("missing"); err == nil {
		t.Fatal("unknown cohort accepted")
	}
	selected, err := d.Template(d.Report.Cohorts[0].ID)
	if err != nil || len(selected.Attempts) != 1 {
		t.Fatal(selected, err)
	}
}

func TestReviewPreservesCauseQualificationAndRejectsAmbiguousDocuments(t *testing.T) {
	dir := t.TempDir()
	a := fixture("one", 1, true, 4096)
	a.Diagnosis.PossibleCauses = []diagnosis.Cause{{ID: "C1", Text: "A possible explanation", SupportingEvidenceIDs: []string{"E1"}, ConflictingEvidenceIDs: []string{}, Uncertainty: "Not confirmed by the snapshot"}}
	save(t, dir, "a.json", a)
	d, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.Template("")
	if err != nil {
		t.Fatal(err)
	}
	c := doc.Attempts[0].Claims[1]
	if c.Uncertainty == "" || len(c.SupportingEvidenceIDs) != 1 || len(c.ConflictingEvidenceIDs) != 0 || c.Kind != "possible_cause" {
		t.Fatal(c)
	}
	doc.Attempts[0].Claims[1].Uncertainty = "Changed qualification"
	if err := d.ApplyReviews([]ReviewDocument{doc}); err == nil {
		t.Fatal("cause qualification silently changed")
	}
	raw, _ := json.Marshal(doc)
	bad := strings.Replace(string(raw), `"reviewer":""`, `"reviewer":"a","reviewer":"b"`, 1)
	if _, err := DecodeReviews([]byte(bad)); err == nil {
		t.Fatal("ambiguous reviewer accepted")
	}
	bad = strings.Replace(string(raw), `"verdict":"unreviewed"`, `"verdict":"unreviewed","Verdict":"supported"`, 1)
	if _, err := DecodeReviews([]byte(bad)); err == nil {
		t.Fatal("case-variant verdict alias accepted")
	}
}
