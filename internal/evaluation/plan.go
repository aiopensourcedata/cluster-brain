package evaluation

import (
	"errors"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
)

// ValidatePlannedResult checks a single result without scanning sibling files.
// The caller must first validate the plan. Content binding is not authenticity.
func ValidatePlannedResult(raw []byte, p experiments.Plan, s experiments.Slot) (Attempt, error) {
	known := false
	for _, slot := range p.Slots {
		known = known || slot == s
	}
	if !known {
		return Attempt{}, errors.New("unknown planned slot")
	}
	l, code := decode(raw)
	if code != "" {
		return Attempt{}, errors.New("invalid saved diagnosis: " + code)
	}
	if l.attempt.PlanID != p.ID || l.attempt.SlotID != s.ID {
		return Attempt{}, errors.New("result has a different plan or slot")
	}
	for _, c := range p.Cases.Cases {
		if c.ID == s.CaseID && matchesPlan(l.attempt, l.config, c, p) {
			return l.attempt, nil
		}
	}
	return Attempt{}, errors.New("result configuration or source differs from plan")
}

func matchesPlan(a Attempt, cfg Configuration, c experiments.Case, p experiments.Plan) bool {
	return a.SourceSHA256 == c.SourceSHA256 && cfg.Provider == p.Settings.Provider && cfg.ModelRequested == p.Settings.Model && cfg.ContextTokens == p.Settings.ContextTokens && cfg.MaxOutputTokens == p.MaxOutputTokens && cfg.PromptVersion == p.PromptVersion && cfg.Strategy == p.Strategy && cfg.BuildRevision == p.Build.Revision && cfg.BuildModified != nil && *cfg.BuildModified == p.Build.Modified && cfg.BinarySHA256 == p.Build.BinarySHA256 && cfg.EndpointSHA256 == p.EndpointHash() && cfg.PaidModelsAllowed != nil && *cfg.PaidModelsAllowed == p.Settings.AllowPaidModels
}

type SlotCoverage struct {
	SlotID             string `json:"slotId"`
	CaseID             string `json:"caseId"`
	Repetition         int    `json:"repetition"`
	Attempts           int    `json:"attempts"`
	FirstOutcome       string `json:"firstOutcome"`
	EventuallyComplete bool   `json:"eventuallyComplete"`
}
type PlanCoverage struct {
	PlanID            string         `json:"planId"`
	Cases             int            `json:"cases"`
	IncidentGroups    int            `json:"incidentGroups"`
	ExpectedSlots     int            `json:"expectedSlots"`
	RecordedSlots     int            `json:"recordedSlots"`
	MissingSlots      []string       `json:"missingSlots"`
	RepeatedSlots     []string       `json:"repeatedSlots"`
	UnplannedAttempts []string       `json:"unplannedAttempts"`
	RejectedBindings  []Issue        `json:"rejectedBindings"`
	Slots             []SlotCoverage `json:"slots"`
	Notice            string         `json:"notice"`
}

func (d *Dataset) ApplyPlan(p experiments.Plan) error {
	if err := p.Validate(); err != nil {
		return err
	}
	r := PlanCoverage{PlanID: p.ID, Cases: len(p.Cases.Cases), ExpectedSlots: len(p.Slots), MissingSlots: []string{}, RepeatedSlots: []string{}, UnplannedAttempts: []string{}, RejectedBindings: []Issue{}, Slots: []SlotCoverage{}, Notice: "Coverage counts bound result artifacts, not proven API requests or diagnosis accuracy. Untagged results are never assigned retroactively. Missing results may include preflight failures or unrecorded requests. Repetitions reuse the same snapshots and are not independent fault injections. Expected outcomes remain in the separate manifest; model answers are not scored against them automatically."}
	cases := map[string]experiments.Case{}
	groups := map[string]bool{}
	for _, c := range p.Cases.Cases {
		cases[c.ID] = c
		groups[c.IncidentGroup] = true
	}
	r.IncidentGroups = len(groups)
	slots := map[string]experiments.Slot{}
	for _, s := range p.Slots {
		slots[s.ID] = s
	}
	rows := map[string][]Attempt{}
	for _, a := range d.Report.Attempts {
		if a.PlanID != p.ID {
			r.UnplannedAttempts = append(r.UnplannedAttempts, a.ID)
			continue
		}
		s, ok := slots[a.SlotID]
		if !ok {
			r.RejectedBindings = append(r.RejectedBindings, Issue{a.ID, "unknown_slot"})
			continue
		}
		c := cases[s.CaseID]
		cfg := d.records[a.ID].config
		if !matchesPlan(a, cfg, c, p) {
			r.RejectedBindings = append(r.RejectedBindings, Issue{a.ID, "plan_configuration_or_source_mismatch"})
			continue
		}
		rows[s.ID] = append(rows[s.ID], a)
	}
	for _, s := range p.Slots {
		v := SlotCoverage{SlotID: s.ID, CaseID: s.CaseID, Repetition: s.Repetition, FirstOutcome: "missing"}
		if list := rows[s.ID]; len(list) > 0 {
			r.RecordedSlots++
			v.Attempts = len(list)
			v.FirstOutcome = firstOutcome(list)
			for _, a := range list {
				v.EventuallyComplete = v.EventuallyComplete || a.Outcome == "complete"
			}
			if len(list) > 1 {
				r.RepeatedSlots = append(r.RepeatedSlots, s.ID)
			}
		} else {
			r.MissingSlots = append(r.MissingSlots, s.ID)
		}
		r.Slots = append(r.Slots, v)
	}
	d.Report.PlanCoverage = &r
	return nil
}

func (d Dataset) PlanHasInvalidBindings() bool {
	return d.Report.PlanCoverage != nil && len(d.Report.PlanCoverage.RejectedBindings) > 0
}
