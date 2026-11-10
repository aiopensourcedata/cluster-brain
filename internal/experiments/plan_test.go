package experiments

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/testsupport"
)

func manifest(t *testing.T) (Cases, string) {
	t.Helper()
	root := t.TempDir()
	file := testsupport.WriteScenarioReport(t, root, "series")
	c, err := ImportCases(context.Background(), root, []string{file})
	if err != nil {
		t.Fatal(err)
	}
	return c, root
}
func pin() BuildPin {
	return BuildPin{Revision: strings.Repeat("a", 40), BinarySHA256: strings.Repeat("b", 64)}
}
func settings() ai.Settings {
	return ai.Settings{Provider: "deepseek", Model: "deepseek-flash", ContextTokens: 16384, AllowPaidModels: true}
}

func TestManifestAndPlanAreDeterministicAndRepetitionsStayGrouped(t *testing.T) {
	c, root := manifest(t)
	c2, err := ImportCases(context.Background(), root, []string{"series/report.json"})
	if err != nil || c.ID != c2.ID || len(c.Cases) != 5 {
		t.Fatal(c2, err)
	}
	p, err := NewPlan(c, settings(), 4096, 3, pin(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Slots) != 15 {
		t.Fatal(len(p.Slots))
	}
	groups := map[string]bool{}
	ids := map[string]bool{}
	for _, v := range c.Cases {
		groups[v.IncidentGroup] = true
	}
	for _, v := range p.Slots {
		if ids[v.ID] {
			t.Fatal("duplicate slot")
		}
		ids[v.ID] = true
	}
	if len(groups) != 1 {
		t.Fatal("model repetitions invented independent incident groups")
	}
	raw, _ := json.Marshal(p)
	decoded, err := DecodePlan(raw)
	if err != nil || decoded.ID != p.ID {
		t.Fatal(err)
	}
	for _, s := range p.Slots {
		if _, err := p.Resolve(s.ID, pin()); err != nil {
			t.Fatal(err)
		}
	}
	decoded.Repetitions++
	if err := decoded.Validate(); err == nil {
		t.Fatal("edited plan accepted")
	}
}

func TestImporterRefusesUnverifiedRunsChangedSourcesAndEscapes(t *testing.T) {
	for _, which := range []string{"unverified", "wrong state", "symlink", "parent", "duplicate"} {
		t.Run(which, func(t *testing.T) {
			c, root := manifest(t)
			reports := []string{"series/report.json"}
			switch which {
			case "unverified":
				file := filepath.Join(root, "series/report.json")
				raw, _ := os.ReadFile(file)
				raw = []byte(strings.Replace(string(raw), `"verified":true`, `"verified":false`, 1))
				if err := os.WriteFile(file, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "wrong state":
				file := filepath.Join(root, c.Cases[0].BundlePath)
				raw, _ := os.ReadFile(file)
				raw = []byte(strings.Replace(string(raw), "1/1 ready", "0/1 ready", 1))
				if err := os.WriteFile(file, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(filepath.Join(root, "series"), filepath.Join(root, "link")); err != nil {
					t.Fatal(err)
				}
				reports = []string{"link/report.json"}
			case "parent":
				reports = []string{"../report.json"}
			case "duplicate":
				reports = append(reports, reports[0])
			}
			if _, err := ImportCases(context.Background(), root, reports); err == nil {
				t.Fatal("invalid source accepted")
			}
		})
	}
}

func TestPlannedSourceAndBuildCannotDrift(t *testing.T) {
	c, root := manifest(t)
	p, err := NewPlan(c, settings(), 4096, 1, pin(), false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, c.Cases[0].BundlePath))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBundle(c.Cases[0], raw); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyBundle(c.Cases[0], append(raw, ' ')); err == nil {
		t.Fatal("modified file accepted")
	}
	wrong := pin()
	wrong.BinarySHA256 = strings.Repeat("c", 64)
	if _, err := p.Resolve(p.Slots[0].ID, wrong); err == nil {
		t.Fatal("different executable accepted")
	}
	wrong = pin()
	wrong.Modified = true
	if _, err := NewPlan(c, settings(), 4096, 1, wrong, false); err == nil {
		t.Fatal("modified build silently accepted")
	}
	if _, err := NewPlan(c, settings(), 4096, 1, wrong, true); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 21, 1000} {
		if _, err := NewPlan(c, settings(), 4096, n, pin(), false); err == nil {
			t.Fatal("repetition bound ignored")
		}
	}
}

func TestHistoricalPromptCanBeInspectedButNotExecuted(t *testing.T) {
	c, _ := manifest(t)
	for _, version := range []string{"snapshot-v1", "snapshot-v2"} {
		p, err := newPlan(c, settings(), 4096, 1, pin(), false, version)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Validate(); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Resolve(p.Slots[0].ID, pin()); err == nil {
			t.Fatal("historical prompt executed by current CLI")
		}
	}
}

func TestMultipleControllerRunsRemainSeparateAndCancellationStopsImport(t *testing.T) {
	root := t.TempDir()
	one := testsupport.WriteScenarioReport(t, root, "one")
	two := testsupport.WriteScenarioReport(t, root, "two")
	c, err := ImportCases(context.Background(), root, []string{two, one})
	if err != nil || len(c.Cases) != 10 {
		t.Fatal(err)
	}
	groups := map[string]bool{}
	for _, v := range c.Cases {
		groups[v.IncidentGroup] = true
	}
	if len(groups) != 2 {
		t.Fatal("independent controller runs merged")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ImportCases(ctx, root, []string{one}); err == nil {
		t.Fatal("cancellation ignored")
	}
}

func TestNewCloudProvidersRequirePlannedChargeConsent(t *testing.T) {
	c, _ := manifest(t)
	for _, provider := range []string{"gemini", "anthropic", "glm"} {
		cfg := settings()
		cfg.Provider = provider
		cfg.Endpoint = ai.DefaultEndpoint(provider)
		cfg.Model = ai.DefaultModel(provider)
		cfg.AllowPaidModels = false
		if _, err := NewPlan(c, cfg, 4096, 1, pin(), false); err == nil {
			t.Fatalf("%s plan accepted without paid policy", provider)
		}
		cfg.AllowPaidModels = true
		if _, err := NewPlan(c, cfg, 4096, 1, pin(), false); err != nil {
			t.Fatal(provider, err)
		}
	}
}
