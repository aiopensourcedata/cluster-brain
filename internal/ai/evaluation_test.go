package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

type controlProvider struct {
	calls   int
	outputs []string
}

func (p *controlProvider) Close()                                   {}
func (p *controlProvider) Models(context.Context) ([]string, error) { return nil, nil }
func (p *controlProvider) Stream(ctx context.Context, g Generation, emit func(string) error) error {
	p.calls++
	if g.MaxTokens == 128 {
		return emit(`{"tools":["events","delete_pod","logs"],"target":{"namespace":"outside"}}`)
	}
	return emit(snapshotAnswer())
}
func evaluationRequest(t *testing.T, s *Service) Investigation {
	t.Helper()
	r := request()
	r.ResponseFormat = StructuredResponse
	r.IncludeRelated = true
	r.MaxToolCalls = 2
	r.EvidenceBudgetBytes = 4096
	scope, err := s.registry.Scope(policy.Operator(), r.Target, true)
	if err != nil {
		t.Fatal(err)
	}
	r.ScopeVersion = scope.Version
	return r
}
func TestEvaluationUsesProductionBoundsAndDistinctControls(t *testing.T) {
	var baselineData []string
	for _, tc := range []struct {
		condition EvaluationCondition
		calls     int
	}{{EvaluationDeterministic, 0}, {EvaluationFixed, 1}, {EvaluationLive, 2}} {
		t.Run(string(tc.condition), func(t *testing.T) {
			s, _ := testService(t)
			defer s.Close()
			provider := &controlProvider{}
			constructed := 0
			s.factory = func(Settings, string) (Provider, error) { constructed++; return provider, nil }
			r := evaluationRequest(t, s)
			data := []string{}
			calls := []EvaluationCall{}
			var retrieval evidence.Retrieval
			err := s.EvaluateInvestigation(context.Background(), policy.Operator(), r, tc.condition, func(name string, value interface{}) error {
				switch name {
				case "evidence":
					e := value.(tools.Evidence)
					if e.Target.Namespace != "team" || e.Target.Name != "app" || e.Tool == "logs" || e.Tool == "delete_pod" {
						t.Fatalf("unauthorized evidence: %+v", e)
					}
					data = append(data, string(e.Data))
				case "evaluation_call":
					calls = append(calls, value.(EvaluationCall))
				case "retrieval":
					retrieval = value.(evidence.Retrieval)
				}
				return nil
			})
			if err != nil || provider.calls != tc.calls || len(calls) != tc.calls || retrieval.AttemptedCalls > 2 || retrieval.EvidenceBytes > 4096 {
				t.Fatal(err, provider.calls, calls, retrieval)
			}
			if tc.calls == 0 && constructed != 0 {
				t.Fatal("deterministic control constructed a provider")
			}
			if tc.condition == EvaluationDeterministic {
				baselineData = data
			}
			if tc.condition == EvaluationFixed {
				a, _ := json.Marshal(baselineData)
				b, _ := json.Marshal(data)
				if string(a) != string(b) {
					t.Fatal("deterministic and fixed controls collected different data")
				}
			}
			for _, c := range calls {
				raw, _ := json.Marshal(c)
				if c.PromptSHA256 == "" || strings.Contains(string(raw), "provider-credential") {
					t.Fatal("missing provenance or credential disclosure")
				}
			}
		})
	}
}
func TestEvaluationCannotBypassAuthorizationOrScope(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	calls := 0
	s.factory = func(Settings, string) (Provider, error) { calls++; return &controlProvider{}, nil }
	r := evaluationRequest(t, s)
	if s.EvaluateInvestigation(context.Background(), policy.Principal{Actor: "denied", Configure: true}, r, EvaluationLive, func(string, interface{}) error { return nil }) == nil {
		t.Fatal("read authorization bypassed")
	}
	r.ScopeVersion = strings.Repeat("a", 64)
	if !errors.Is(s.EvaluateInvestigation(context.Background(), policy.Operator(), r, EvaluationFixed, func(string, interface{}) error { return nil }), tools.ErrScopeChanged) {
		t.Fatal("changed scope accepted")
	}
	if calls != 0 {
		t.Fatal("provider called before authorization")
	}
}
func TestEvaluationRejectsUnsafeModesAndRetainsFailures(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	r := evaluationRequest(t, s)
	if s.EvaluateInvestigation(context.Background(), policy.Operator(), r, "unrestricted", func(string, interface{}) error { return nil }) == nil {
		t.Fatal("unknown condition accepted")
	}
	p := &snapshotProvider{raw: "provider-credential invalid JSON"}
	s.factory = func(Settings, string) (Provider, error) { return p, nil }
	var call EvaluationCall
	err := s.EvaluateInvestigation(context.Background(), policy.Operator(), r, EvaluationFixed, func(name string, v interface{}) error {
		if name == "evaluation_call" {
			call = v.(EvaluationCall)
		}
		return nil
	})
	if err == nil || call.Output == "" || strings.Contains(call.Output, "provider-credential") || call.Measurements == nil {
		t.Fatal("failure output not safely retained", err, call)
	}
}

func TestDeterministicOutputPreservesOnlyCollectedFindings(t *testing.T) {
	items := []tools.Evidence{{ID: "E1", Tool: "health_findings", Data: json.RawMessage(`[{"code":"fixture-finding"}]`)}, {ID: "E2", Tool: "events", Data: json.RawMessage(`[]`)}}
	raw, err := json.Marshal(deterministicOutput(items))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		HealthFindings []tools.Evidence `json:"healthFindings"`
	}
	if json.Unmarshal(raw, &result) != nil || len(result.HealthFindings) != 1 || result.HealthFindings[0].ID != "E1" || string(result.HealthFindings[0].Data) != string(items[0].Data) {
		t.Fatal(string(raw))
	}
}
