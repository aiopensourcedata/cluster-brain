package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
)

func TestReviewTemplateAndUnreviewedReportCLI(t *testing.T) {
	dir, _ := reportInputs(t)
	review := filepath.Join(t.TempDir(), "review.json")
	out := filepath.Join(t.TempDir(), "report.json")
	if err := run(context.Background(), []string{"review-template", "-dir", dir, "-out", review}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(review)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := evaluation.DecodeReviews(raw)
	if err != nil || len(doc.Attempts) != 1 || doc.Attempts[0].Claims[0].Verdict != "unreviewed" {
		t.Fatal(doc, err)
	}
	info, _ := os.Stat(review)
	if info.Mode().Perm() != 0600 {
		t.Fatal(info.Mode())
	}
	if err := run(context.Background(), []string{"report", "-dir", dir, "-reviews", review, "-out", out}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(out)
	var report evaluation.Report
	if json.Unmarshal(raw, &report) != nil || report.Reviews == nil || report.Reviews.UniqueReviewedClaims != 0 || report.Reviews.AvailableClaims != 1 {
		t.Fatal(string(raw))
	}
	// Invalid annotations must not produce an apparently reviewed report.
	doc.Attempts[0].Claims[0].Text = "Changed claim"
	raw, _ = json.Marshal(doc)
	if err := os.WriteFile(review, raw, 0600); err != nil {
		t.Fatal(err)
	}
	badOut := filepath.Join(t.TempDir(), "bad.json")
	if err := run(context.Background(), []string{"report", "-dir", dir, "-reviews", review, "-out", badOut}, &bytes.Buffer{}); err == nil {
		t.Fatal("altered claim accepted")
	}
	if _, err := os.Stat(badOut); !os.IsNotExist(err) {
		t.Fatal("invalid annotations left a report")
	}
}
