// Package batch executes fixed slots with durable local intent records. It has
// no provider credentials, network client or Kubernetes operations of its own.
package batch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evaluation"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
)

type Options struct {
	Plan                  experiments.Plan
	Build                 experiments.BuildPin
	SourceRoot, Directory string
	MaxSlots              int
	DryRun                bool
}

// Invoke must save to the new private result path, with the plan/slot binding.
// It receives only the pinned bundle bytes. The orchestrator never retries it.
type Invoke func(context.Context, []byte, experiments.Slot, string) error
type Check func([]byte) error

type SlotStatus struct {
	SlotID string `json:"slotId"`
	State  string `json:"state"`
}
type Summary struct {
	SchemaVersion     string       `json:"schemaVersion"`
	PlanID            string       `json:"planId"`
	DryRun            bool         `json:"dryRun"`
	InventoryComplete bool         `json:"inventoryComplete"`
	Planned           int          `json:"planned"`
	Executed          int          `json:"executed"`
	Complete          int          `json:"complete"`
	Failed            int          `json:"failed"`
	Pending           int          `json:"pending"`
	Unrecorded        int          `json:"unrecorded"`
	Uncertain         int          `json:"uncertain"`
	Recovered         int          `json:"recovered"`
	Slots             []SlotStatus `json:"slots"`
}

func (r *Summary) count() {
	r.Complete, r.Failed, r.Pending, r.Unrecorded, r.Uncertain = 0, 0, 0, 0, 0
	for _, s := range r.Slots {
		switch s.State {
		case "complete":
			r.Complete++
		case "failed":
			r.Failed++
		case "pending":
			r.Pending++
		case "unrecorded":
			r.Unrecorded++
		case "uncertain":
			r.Uncertain++
		}
	}
}

func Run(ctx context.Context, o Options, check Check, invoke Invoke) (Summary, error) {
	r := Summary{SchemaVersion: "cluster-brain/batch-summary/v1", PlanID: o.Plan.ID, DryRun: o.DryRun, Planned: len(o.Plan.Slots), Slots: []SlotStatus{}}
	if err := o.Plan.Validate(); err != nil {
		return r, err
	}
	if _, err := o.Plan.Resolve(o.Plan.Slots[0].ID, o.Build); err != nil {
		return r, err
	}
	if o.MaxSlots < 1 || o.MaxSlots > experiments.MaxSlots {
		return r, errors.New("max-slots must be 1–512")
	}
	if !o.DryRun && (check == nil || invoke == nil) {
		return r, errors.New("execution requires local preflight and invocation callbacks")
	}
	// Check every case before opening a ledger or making any call. Read again
	// immediately before each intent so calls consume pinned bytes, not a path.
	for _, c := range o.Plan.Cases.Cases {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		raw, err := experiments.ReadBundle(o.SourceRoot, c)
		if err != nil {
			return r, err
		}
		if check != nil {
			if err := check(raw); err != nil {
				return r, err
			}
		}
	}
	s, err := openStore(o.Directory, o.Plan, o.DryRun)
	if err != nil {
		return r, err
	}
	if s != nil {
		defer s.close()
	}
	for _, slot := range o.Plan.Slots {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		state := "pending"
		if s != nil {
			var recovered bool
			state, recovered, err = s.inspect(o.Plan, slot, o.DryRun, true)
			if err != nil {
				return r, err
			}
			if recovered {
				r.Recovered++
			}
		}
		r.Slots = append(r.Slots, SlotStatus{SlotID: slot.ID, State: state})
	}
	r.count()
	r.InventoryComplete = true
	if o.DryRun {
		return r, nil
	}
	cases := map[string]experiments.Case{}
	for _, c := range o.Plan.Cases.Cases {
		cases[c.ID] = c
	}
	for i, slot := range o.Plan.Slots {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		if r.Executed >= o.MaxSlots {
			break
		}
		if r.Slots[i].State != "pending" {
			continue
		}
		raw, err := experiments.ReadBundle(o.SourceRoot, cases[slot.CaseID])
		if err != nil {
			return r, err
		}
		if err := check(raw); err != nil {
			return r, err
		}
		if err := ctx.Err(); err != nil {
			return r, err
		}
		e := Event{SchemaVersion: LedgerSchema, PlanID: o.Plan.ID, SlotID: slot.ID, Kind: "intent", At: time.Now().UTC()}
		if err := s.write("ledger/"+slot.ID+"-intent.json", e); err != nil {
			return r, err
		}
		r.Executed++
		r.Slots[i].State = "uncertain"
		r.count()
		// Errors may contain untrusted provider text. Persist only validated
		// results or the static unrecorded state, never the callback's error.
		_ = invoke(ctx, raw, slot, filepath.Join(o.Directory, "results", slot.ID+".json"))
		state, _, err := s.inspect(o.Plan, slot, false, false)
		if err != nil {
			return r, err
		}
		if state == "uncertain" {
			e.Kind, e.At = "unrecorded", time.Now().UTC()
			if err := s.write("ledger/"+slot.ID+"-finish.json", e); err != nil {
				return r, err
			}
			state = "unrecorded"
		}
		r.Slots[i].State = state
		r.count()
		if err := ctx.Err(); err != nil {
			return r, err
		}
		// No result is a local/export failure, not a known provider failure.
		// Stop to avoid spending on subsequent slots with a broken local setup.
		if state == "unrecorded" {
			return r, errors.New("invocation saved no result; inspect local inputs and provider configuration before resuming")
		}
		if state == "failed" {
			result, err := s.read("results/" + slot.ID + ".json")
			if err != nil {
				return r, err
			}
			a, err := evaluation.ValidatePlannedResult(result, o.Plan, slot)
			if err != nil {
				return r, err
			}
			if a.HTTPStatus >= 300 && a.HTTPStatus < 500 {
				return r, errors.New("batch paused after provider redirect or request rejection; inspect the saved failure before resuming; no automatic retry")
			}
		}
	}
	return r, nil
}

func (s *store) inspect(p experiments.Plan, slot experiments.Slot, dry, recovering bool) (string, bool, error) {
	intent, err := s.event("ledger/"+slot.ID+"-intent.json", p, slot)
	if err != nil {
		return "", false, err
	}
	finish, err := s.event("ledger/"+slot.ID+"-finish.json", p, slot)
	if err != nil {
		return "", false, err
	}
	raw, readErr := s.read("results/" + slot.ID + ".json")
	exists := !os.IsNotExist(readErr)
	if exists && readErr != nil {
		return "", false, readErr
	}
	if intent == nil {
		if finish != nil || exists {
			return "", false, errors.New("orphan result or finish record without intent")
		}
		return "pending", false, nil
	}
	if intent.Kind != "intent" || finish != nil && (finish.Kind == "intent" || finish.At.Before(intent.At)) {
		return "", false, errors.New("inconsistent ledger event order")
	}
	if !exists {
		if finish == nil {
			return "uncertain", false, nil
		}
		if finish.Kind != "unrecorded" {
			return "", false, errors.New("recorded result is missing; refusing to repeat it")
		}
		return "unrecorded", false, nil
	}
	a, err := evaluation.ValidatePlannedResult(raw, p, slot)
	if err != nil {
		return "", false, err
	}
	digest := experiments.HashBytes(raw)
	if finish != nil {
		if finish.Kind != "recorded" || finish.ResultSHA256 != digest || finish.Outcome != a.Outcome {
			return "", false, errors.New("saved result differs from ledger")
		}
		return a.Outcome, false, nil
	}
	if !dry {
		// The result may have been saved just before a crash. Validate and sync
		// it before repairing the finish record; never call the provider again.
		f, err := s.root.Open("results/" + slot.ID + ".json")
		if err != nil {
			return "", false, err
		}
		err = f.Sync()
		f.Close()
		if err != nil {
			return "", false, err
		}
		if err := s.syncDirectory("results/" + slot.ID + ".json"); err != nil {
			return "", false, err
		}
		e := Event{SchemaVersion: LedgerSchema, PlanID: p.ID, SlotID: slot.ID, Kind: "recorded", At: time.Now().UTC(), ResultSHA256: digest, Outcome: a.Outcome, Recovered: recovering}
		if err := s.write("ledger/"+slot.ID+"-finish.json", e); err != nil {
			return "", false, err
		}
	}
	return a.Outcome, !dry && recovering, nil
}
