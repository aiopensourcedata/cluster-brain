package evaluation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
	"github.com/aiopensourcedata/cluster-brain/internal/testsupport"
)

func TestPlanCoverageKeepsFailuresMissingRepeatsAndLegacySeparate(t *testing.T) {
	root := t.TempDir()
	report := testsupport.WriteScenarioReport(t, root, "run")
	cases, err := experiments.ImportCases(context.Background(), root, []string{report})
	if err != nil {
		t.Fatal(err)
	}
	p, err := experiments.NewPlan(cases, ai.Settings{Provider: "deepseek", Model: "deepseek-flash", ContextTokens: 16384, AllowPaidModels: true}, 4096, 3, experiments.BuildPin{Revision: strings.Repeat("a", 40), BinarySHA256: strings.Repeat("b", 64)}, false)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bound := func(minute int, complete bool) artifact {
		a := fixture("planned", minute, complete, 4096)
		a.SourceSHA256 = p.Cases.Cases[0].SourceSHA256
		a.PromptVersion = p.PromptVersion
		a.PlanID, a.SlotID = p.ID, p.Slots[0].ID
		a.BinarySHA256, a.EndpointSHA256 = p.Build.BinarySHA256, p.EndpointHash()
		a.PaidModelsAllowed = &p.Settings.AllowPaidModels
		return a
	}
	save(t, dir, "failed.json", bound(1, false))
	save(t, dir, "retry.json", bound(2, true))
	save(t, dir, "legacy.json", fixture("legacy", 3, true, 4096))
	d, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.ApplyPlan(p); err != nil {
		t.Fatal(err)
	}
	c := d.Report.PlanCoverage
	if c.ExpectedSlots != 15 || c.RecordedSlots != 1 || len(c.MissingSlots) != 14 || len(c.RepeatedSlots) != 1 || len(c.UnplannedAttempts) != 1 || c.IncidentGroups != 1 || d.PlanHasInvalidBindings() || c.Slots[0].FirstOutcome != "failed" || !c.Slots[0].EventuallyComplete {
		t.Fatalf("%+v", c)
	}
	bad := bound(4, true)
	bad.ModelRequested = "different-model"
	save(t, dir, "mismatch.json", bad)
	unknown := bound(5, true)
	unknown.SlotID = strings.Repeat("c", 64)
	save(t, dir, "unknown.json", unknown)
	d, err = Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.ApplyPlan(p); err != nil {
		t.Fatal(err)
	}
	if !d.PlanHasInvalidBindings() || len(d.Report.PlanCoverage.RejectedBindings) != 2 || d.Report.PlanCoverage.RecordedSlots != 1 {
		t.Fatal(d.Report.PlanCoverage)
	}
	bad.PaidModelsAllowed = nil
	raw, _ := json.Marshal(bad)
	if _, code := decode(raw); code != "invalid_plan_binding" {
		t.Fatal(code)
	}
}
