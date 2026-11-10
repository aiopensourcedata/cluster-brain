package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/diagnosis"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
	"github.com/aiopensourcedata/cluster-brain/internal/testsupport"
)

func fixture(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	report := testsupport.WriteScenarioReport(t, root, "run")
	c, err := experiments.ImportCases(context.Background(), root, []string{report})
	if err != nil {
		t.Fatal(err)
	}
	pin := experiments.BuildPin{Revision: strings.Repeat("a", 40), BinarySHA256: strings.Repeat("b", 64)}
	p, err := experiments.NewPlan(c, ai.Settings{Provider: "ollama", Model: "test-local", ContextTokens: 16384}, 4096, 1, pin, false)
	if err != nil {
		t.Fatal(err)
	}
	return Options{Plan: p, Build: pin, SourceRoot: root, Directory: filepath.Join(t.TempDir(), "batch"), MaxSlots: 512}
}

func noop([]byte) error { return nil }

func result(t *testing.T, o Options, raw []byte, slot experiments.Slot, path string, failed bool) {
	t.Helper()
	b, err := evidence.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{"target": b.Run.Target, "captureStartedAt": b.Run.StartedAt, "captureFinishedAt": b.FinishedAt, "evidence": b.Evidence})
	now := time.Now().UTC()
	a := struct {
		ai.SnapshotResult
		BuildRevision     string `json:"buildRevision"`
		BuildModified     bool   `json:"buildModified"`
		BinarySHA256      string `json:"binarySha256"`
		EndpointSHA256    string `json:"endpointSha256"`
		PaidModelsAllowed bool   `json:"paidModelsAllowed"`
		PlanID            string `json:"planId"`
		SlotID            string `json:"slotId"`
	}{SnapshotResult: ai.SnapshotResult{SchemaVersion: ai.SnapshotSchema, Strategy: o.Plan.Strategy, PromptVersion: o.Plan.PromptVersion, SourceSHA256: experiments.SourceHash(b), InputSHA256: experiments.HashBytes(input), Input: input, Provider: o.Plan.Settings.Provider, ModelRequested: o.Plan.Settings.Model, RoutedModel: "unknown", ContextTokens: o.Plan.Settings.ContextTokens, MaxOutputTokens: o.Plan.MaxOutputTokens, StartedAt: now, FinishedAt: now, Outcome: "complete"}, BuildRevision: o.Build.Revision, BuildModified: o.Build.Modified, BinarySHA256: o.Build.BinarySHA256, EndpointSHA256: o.Plan.EndpointHash(), PaidModelsAllowed: o.Plan.Settings.AllowPaidModels, PlanID: o.Plan.ID, SlotID: slot.ID}
	if failed {
		a.Outcome = "failed"
		a.Failure = "response_token_limit"
		a.FailureDetails = &ai.FailureDetails{Stage: "generation", FinishReason: "length"}
	} else {
		a.Diagnosis = &diagnosis.Answer{SchemaVersion: diagnosis.SchemaVersion, Disposition: "assessment", Observations: []diagnosis.Observation{{ID: "O1", Text: "Observed a deployment", EvidenceIDs: []string{"E1"}}}, PossibleCauses: []diagnosis.Cause{}, Uncertainty: []string{"No metrics"}, NextChecks: []diagnosis.NextCheck{}}
	}
	encoded, _ := json.Marshal(a)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDryRunPartialResumeAndFailedResultsNeverRetried(t *testing.T) {
	o := fixture(t)
	o.DryRun = true
	r, err := Run(context.Background(), o, nil, nil)
	if err != nil || r.Pending != 5 || r.Executed != 0 {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(o.Directory); !os.IsNotExist(err) {
		t.Fatal("dry-run created directory")
	}
	o.DryRun = false
	o.MaxSlots = 2
	calls := 0
	invoke := func(ctx context.Context, raw []byte, s experiments.Slot, path string) error {
		calls++
		result(t, o, raw, s, path, calls == 2)
		return errors.New("untrusted upstream secret")
	}
	r, err = Run(context.Background(), o, noop, invoke)
	if err != nil || calls != 2 || r.Complete != 1 || r.Failed != 1 || r.Pending != 3 || r.Recovered != 0 {
		t.Fatal(r, err)
	}
	o.MaxSlots = 512
	r, err = Run(context.Background(), o, noop, invoke)
	if err != nil || calls != 5 || r.Executed != 3 || r.Pending != 0 || r.Failed != 1 {
		t.Fatal(r, err)
	}
	r, err = Run(context.Background(), o, noop, invoke)
	if err != nil || calls != 5 || r.Executed != 0 {
		t.Fatal(r, err)
	}
}

func TestCrashRecoveryNeverRepeatsUncertainOrSavedSlot(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "intent only", true: "saved before crash"}[saved], func(t *testing.T) {
			o := fixture(t)
			func() {
				defer func() {
					if recover() == nil {
						t.Error("expected simulated crash")
					}
				}()
				_, _ = Run(context.Background(), o, noop, func(ctx context.Context, raw []byte, s experiments.Slot, path string) error {
					if saved {
						result(t, o, raw, s, path, false)
					}
					panic("simulated process interruption")
				})
			}()
			o.DryRun = true
			r, err := Run(context.Background(), o, nil, nil)
			if err != nil || r.Executed != 0 || saved && r.Complete != 1 || !saved && r.Uncertain != 1 {
				t.Fatal(r, err)
			}
			if _, err := os.Stat(filepath.Join(o.Directory, "ledger", o.Plan.Slots[0].ID+"-finish.json")); !os.IsNotExist(err) {
				t.Fatal("dry-run repaired ledger")
			}
			o.DryRun = false
			calls := 0
			r, err = Run(context.Background(), o, noop, func(ctx context.Context, raw []byte, s experiments.Slot, path string) error {
				if s.ID == o.Plan.Slots[0].ID {
					t.Fatal("interrupted slot repeated")
				}
				calls++
				result(t, o, raw, s, path, false)
				return nil
			})
			if err != nil || calls != 4 || saved && (r.Complete != 5 || r.Recovered != 1) || !saved && (r.Uncertain != 1 || r.Complete != 4) {
				t.Fatal(r, err)
			}
		})
	}
}

func TestCorruptionOrConflictingFilesPreventAllNewCalls(t *testing.T) {
	for _, mode := range []string{"deleted result", "changed result", "orphan", "symlink", "partial intent", "unknown file", "other plan"} {
		t.Run(mode, func(t *testing.T) {
			o := fixture(t)
			o.MaxSlots = 1
			_, err := Run(context.Background(), o, noop, func(ctx context.Context, raw []byte, s experiments.Slot, path string) error {
				result(t, o, raw, s, path, false)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(o.Directory, "results", o.Plan.Slots[0].ID+".json")
			switch mode {
			case "deleted result":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "changed result":
				raw, _ := os.ReadFile(path)
				if err := os.WriteFile(path, append(raw, ' '), 0600); err != nil {
					t.Fatal(err)
				}
			case "orphan":
				if err := os.Remove(filepath.Join(o.Directory, "ledger", o.Plan.Slots[0].ID+"-intent.json")); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(path, filepath.Join(o.Directory, "results", o.Plan.Slots[1].ID+".json")); err != nil {
					t.Fatal(err)
				}
			case "partial intent":
				if err := os.WriteFile(filepath.Join(o.Directory, "ledger", o.Plan.Slots[1].ID+"-intent.json"), []byte(`{"schemaVersion":`), 0600); err != nil {
					t.Fatal(err)
				}
			case "unknown file":
				if err := os.WriteFile(filepath.Join(o.Directory, "results", "other.json"), []byte(`{}`), 0600); err != nil {
					t.Fatal(err)
				}
			case "other plan":
				o.Plan, err = experiments.NewPlan(o.Plan.Cases, o.Plan.Settings, 1024, 1, o.Build, false)
				if err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			if _, err := Run(context.Background(), o, noop, func(context.Context, []byte, experiments.Slot, string) error { calls++; return nil }); err == nil || calls != 0 {
				t.Fatal(err, calls)
			}
		})
	}
}

func TestLockPreflightAndCancellation(t *testing.T) {
	o := fixture(t)
	s, err := openStore(o.Directory, o.Plan, false)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	invoke := func(context.Context, []byte, experiments.Slot, string) error { calls++; return nil }
	if _, err := Run(context.Background(), o, noop, invoke); err == nil || calls != 0 {
		t.Fatal("concurrent writer allowed", err)
	}
	s.close()
	ctx, cancel := context.WithCancel(context.Background())
	r, err := Run(ctx, o, noop, func(context.Context, []byte, experiments.Slot, string) error {
		calls++
		cancel()
		return errors.New("private credential in provider error")
	})
	if !errors.Is(err, context.Canceled) || calls != 1 || r.Unrecorded != 1 || r.Pending != 4 {
		t.Fatal(r, err)
	}
	o.DryRun = true
	r, err = Run(context.Background(), o, nil, nil)
	if err != nil || r.Unrecorded != 1 {
		t.Fatal(r, err)
	}
	raw, _ := os.ReadFile(filepath.Join(o.Directory, "ledger", o.Plan.Slots[0].ID+"-finish.json"))
	if strings.Contains(string(raw), "private") {
		t.Fatal("callback error persisted")
	}
	other := fixture(t)
	if _, err := Run(context.Background(), other, func([]byte) error { return errors.New("local validation failed") }, invoke); err == nil {
		t.Fatal("preflight ignored")
	}
	if _, err := os.Stat(other.Directory); !os.IsNotExist(err) {
		t.Fatal("failed preflight created ledger")
	}
}

func TestChangedSourceAndUnrelatedDirectoryCauseNoCalls(t *testing.T) {
	for _, mode := range []string{"source", "directory"} {
		t.Run(mode, func(t *testing.T) {
			o := fixture(t)
			if mode == "source" {
				file := filepath.Join(o.SourceRoot, o.Plan.Cases.Cases[4].BundlePath)
				raw, _ := os.ReadFile(file)
				if err := os.WriteFile(file, append(raw, ' '), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Mkdir(o.Directory, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(o.Directory, "keep.txt"), []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			if _, err := Run(context.Background(), o, noop, func(context.Context, []byte, experiments.Slot, string) error { calls++; return nil }); err == nil || calls != 0 {
				t.Fatal(err, calls)
			}
			if _, err := os.Stat(filepath.Join(o.Directory, "runner.lock")); !os.IsNotExist(err) {
				t.Fatal("rejected inputs created a ledger")
			}
		})
	}
}

// The child deliberately dies without running deferred closes. This verifies
// kernel lock release and the persisted state that an actual process leaves.
func TestBatchProcessCrashHelper(t *testing.T) {
	mode := os.Getenv("CLUSTER_BRAIN_TEST_CRASH")
	if mode == "" {
		t.Skip("subprocess helper")
	}
	raw, err := os.ReadFile(os.Getenv("CLUSTER_BRAIN_TEST_PLAN"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := experiments.DecodePlan(raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("CLUSTER_BRAIN_TEST_DIRECTORY")
	s, err := openStore(dir, p, false)
	if err != nil {
		t.Fatal(err)
	}
	slot := p.Slots[0]
	if err := s.write("ledger/"+slot.ID+"-intent.json", Event{SchemaVersion: LedgerSchema, PlanID: p.ID, SlotID: slot.ID, Kind: "intent", At: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if mode == "result" {
		raw, err := experiments.ReadBundle(os.Getenv("CLUSTER_BRAIN_TEST_SOURCE"), p.Cases.Cases[0])
		if err != nil {
			t.Fatal(err)
		}
		result(t, Options{Plan: p, Build: p.Build}, raw, slot, filepath.Join(dir, "results", slot.ID+".json"), false)
	}
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	os.Exit(74)
}

func TestResumeAfterKilledProcess(t *testing.T) {
	for _, mode := range []string{"intent", "result"} {
		t.Run(mode, func(t *testing.T) {
			o := fixture(t)
			planFile := filepath.Join(t.TempDir(), "plan.json")
			raw, _ := json.Marshal(o.Plan)
			if err := os.WriteFile(planFile, raw, 0600); err != nil {
				t.Fatal(err)
			}
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(binary, "-test.run=^TestBatchProcessCrashHelper$")
			cmd.Env = append(os.Environ(), "CLUSTER_BRAIN_TEST_CRASH="+mode, "CLUSTER_BRAIN_TEST_PLAN="+planFile, "CLUSTER_BRAIN_TEST_DIRECTORY="+o.Directory, "CLUSTER_BRAIN_TEST_SOURCE="+o.SourceRoot)
			if output, err := cmd.CombinedOutput(); err == nil || len(output) != 0 {
				t.Fatalf("child did not reach silent forced exit: %s %v", output, err)
			}
			calls := 0
			r, err := Run(context.Background(), o, noop, func(ctx context.Context, raw []byte, slot experiments.Slot, path string) error {
				if slot.ID == o.Plan.Slots[0].ID {
					t.Fatal("killed process slot repeated")
				}
				calls++
				result(t, o, raw, slot, path, false)
				return nil
			})
			if err != nil || calls != 4 || mode == "intent" && r.Uncertain != 1 || mode == "result" && (r.Recovered != 1 || r.Complete != 5) {
				t.Fatal(r, err)
			}
		})
	}
}
