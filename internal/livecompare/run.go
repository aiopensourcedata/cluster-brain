// Package livecompare runs local matched controls through the production investigator.
// Case labels are evaluator metadata and are never passed into model context.
package livecompare

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const Schema = "cluster-brain/live-comparison/v1"

type Case struct {
	ID                  string       `json:"id"`
	IncidentGroup       string       `json:"incidentGroup"`
	Application         string       `json:"application"`
	FaultFamily         string       `json:"faultFamily"`
	Split               string       `json:"split"`
	Target              tools.Target `json:"target"`
	ExpectedUID         string       `json:"expectedUid"`
	Question            string       `json:"question"`
	MaxToolCalls        int          `json:"maxToolCalls"`
	EvidenceBudgetBytes int          `json:"evidenceBudgetBytes"`
}

func (c Case) Validate() error {
	for _, v := range []string{c.ID, c.IncidentGroup, c.Application, c.FaultFamily, c.ExpectedUID} {
		if v == "" || len(v) > 200 || sanitize.Text(v) != v {
			return errors.New("case requires bounded evaluator identifiers and expected resource UID")
		}
	}
	if c.Split != "development" && c.Split != "held-out" {
		return errors.New("case split must be development or held-out")
	}
	if c.Target.Namespace == "" {
		return errors.New("comparison cases must target namespaced resources")
	}
	r := ai.Investigation{Target: c.Target, Question: c.Question, ShareContext: true, MaxToolCalls: c.MaxToolCalls, EvidenceBudgetBytes: c.EvidenceBudgetBytes}
	if c.MaxToolCalls < 1 || c.EvidenceBudgetBytes < 512 {
		return errors.New("comparison requires explicit call and evidence budgets")
	}
	return r.Validate()
}

type Event struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}
type Result struct {
	SchemaVersion   string                 `json:"schemaVersion"`
	CaseID          string                 `json:"caseId"`
	IncidentGroup   string                 `json:"incidentGroup"`
	Condition       ai.EvaluationCondition `json:"condition"`
	Position        int                    `json:"position"`
	StartedAt       time.Time              `json:"startedAt"`
	FinishedAt      time.Time              `json:"finishedAt"`
	DurationSeconds float64                `json:"durationSeconds"`
	BeforeSHA256    string                 `json:"beforeSha256"`
	AfterSHA256     string                 `json:"afterSha256"`
	StateDrift      bool                   `json:"stateDrift"`
	Synced          bool                   `json:"synced"`
	WatchWarnings   int                    `json:"watchWarnings"`
	Outcome         string                 `json:"outcome"`
	Failure         string                 `json:"failure,omitempty"`
	Events          []Event                `json:"events"`
	Notice          string                 `json:"notice"`
}

func Order(seed int64) []ai.EvaluationCondition {
	v := []ai.EvaluationCondition{ai.EvaluationDeterministic, ai.EvaluationFixed, ai.EvaluationLive}
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
	return v
}

// OrderForCase derives a reproducible within-case order from a comparison seed.
// Reusing one global seed does not force every incident into the same order.
func OrderForCase(seed int64, caseID string) []ai.EvaluationCondition {
	raw, _ := json.Marshal([]interface{}{seed, caseID})
	digest := sha256.Sum256(raw)
	return Order(int64(binary.LittleEndian.Uint64(digest[:8])))
}
func Fingerprint(store *cluster.Store, namespace string) string {
	versions := [][3]string{}
	for _, u := range store.Objects() {
		if u.GetNamespace() == namespace {
			versions = append(versions, [3]string{cluster.ID(u.GetKind(), u.GetNamespace(), u.GetName()), string(u.GetUID()), u.GetResourceVersion()})
		}
	}
	raw, _ := json.Marshal(versions)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

type Runner struct {
	Service  *ai.Service
	Registry *tools.Registry
}

func (r Runner) Run(ctx context.Context, c Case, seed int64, save func(Result) error) error {
	if err := c.Validate(); err != nil {
		return err
	}
	actor := policy.Operator()
	root, ok := r.Registry.Store.Get(c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if !ok || string(root.GetUID()) != c.ExpectedUID {
		return errors.New("case target is missing or was recreated")
	}
	approved, err := r.Registry.Scope(actor, c.Target, true)
	if err != nil {
		return err
	}
	request := ai.Investigation{Target: c.Target, Question: c.Question, ShareContext: true, IncludeRelated: true, ScopeVersion: approved.Version, ResponseFormat: ai.StructuredResponse, RetrievalStrategy: ai.StatusFirst, MaxToolCalls: c.MaxToolCalls, EvidenceBudgetBytes: c.EvidenceBudgetBytes}
	baseline := Fingerprint(r.Registry.Store, c.Target.Namespace)
	anyFailed := false
	for position, condition := range OrderForCase(seed, c.ID) {
		result := Result{SchemaVersion: Schema, CaseID: c.ID, IncidentGroup: c.IncidentGroup, Condition: condition, Position: position + 1, StartedAt: time.Now().UTC(), BeforeSHA256: Fingerprint(r.Registry.Store, c.Target.Namespace), Events: []Event{}, Outcome: "complete", Notice: "Local live pipeline comparison; no semantic labels inferred. Conditions share approved scope and explicit budgets. Informer inventory is not an atomic cluster snapshot; unchanged fingerprints do not prove freshness. Case/repeated-response dependence must be preserved in analysis."}
		start := time.Now()
		err := r.Service.EvaluateInvestigation(ctx, actor, request, condition, func(name string, value interface{}) error {
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			// Keep structured evidence, provenance and bounded outputs, not repeated UI tokens.
			switch name {
			case "progress", "token", "observation":
				return nil
			}
			if len(result.Events) >= 96 || len(raw) > 256<<10 {
				return errors.New("comparison event limit")
			}
			result.Events = append(result.Events, Event{Name: name, Data: raw})
			return nil
		})
		result.DurationSeconds = time.Since(start).Seconds()
		result.FinishedAt = time.Now().UTC()
		result.AfterSHA256 = Fingerprint(r.Registry.Store, c.Target.Namespace)
		result.StateDrift = result.BeforeSHA256 != baseline || result.AfterSHA256 != baseline
		ready, _, warnings := r.Registry.Store.SyncStatus()
		result.Synced = ready
		result.WatchWarnings = len(warnings)
		if err != nil {
			result.Outcome = "failed"
			result.Failure = "investigation_failed"
			if ctx.Err() != nil {
				result.Failure = "cancelled"
			}
			if errors.Is(err, tools.ErrScopeChanged) {
				result.Failure = "scope_changed"
			}
			anyFailed = true
		}
		if err := save(result); err != nil {
			return err
		}
	}
	if anyFailed {
		return errors.New("one or more conditions failed; saved outcomes remain part of the ledger")
	}
	return nil
}
