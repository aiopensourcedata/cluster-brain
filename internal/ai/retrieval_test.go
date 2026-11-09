package ai

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func retrievalFixture(t *testing.T) (*Service, Investigation, tools.Scope) {
	t.Helper()
	s, _ := testService(t)
	t.Cleanup(s.Close)
	r := request()
	scope, err := s.registry.Scope(policy.Operator(), r.Target, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"z-healthy", "a-healthy", "b-unhealthy"} {
		status := map[string]any{"phase": "Running", "conditions": []any{map[string]any{"type": "Ready", "status": "True"}}}
		if name == "b-unhealthy" {
			status = map[string]any{"phase": "Failed"}
		}
		u := &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"namespace": "team", "name": name, "uid": name, "resourceVersion": "rv-opaque"}, "status": status}}
		s.registry.Store.Upsert("Pod", u)
		u, _ = s.registry.Store.Get("Pod", "team", name)
		scope.Resources = append(scope.Resources, cluster.Summary(u))
		scope.UIDs[tools.Target{Kind: "Pod", Namespace: "team", Name: name}.ID()] = name
	}
	r.IncludeRelated = true
	return s, r, scope
}

func collect(t *testing.T, s *Service, r Investigation, scope tools.Scope, plan []string, budget int) ([]tools.Evidence, evidence.Retrieval) {
	t.Helper()
	var report evidence.Retrieval
	out, err := s.collectEvidence(context.Background(), policy.Operator(), r, scope, plan, []string{"known-credential"}, budget, func(event string, value any) error {
		if event == "retrieval" {
			report = value.(evidence.Retrieval)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.EvidenceBytes != jsonSize(out) || report.EvidenceBytes > budget || report.AttemptedCalls > report.MaxToolCalls || len(out) > 24 {
		t.Fatal("invalid collection accounting", report)
	}
	return out, report
}

func TestSingleTargetPlanExcludesRelatedResources(t *testing.T) {
	r := request()
	r.IncludeRelated = false
	calls := planCalls(r, tools.Scope{}, []string{"resource_status", "events", "related_resources"})
	if len(calls) != 2 {
		t.Fatalf("unexpected single-target plan: %+v", calls)
	}
	for _, call := range calls {
		if call.name == "related_resources" {
			t.Fatal("related_resources escaped a single-target investigation")
		}
		if call.target != r.Target {
			t.Fatalf("single-target plan escaped the root: %+v", call)
		}
	}
}

func TestRetrievalStrategiesPreserveBaselineAndPrioritizeWithinScope(t *testing.T) {
	_, r, scope := retrievalFixture(t)
	plan := []string{"resource_status", "events", "metrics", "logs", "delete_pod"}
	baseline := planCalls(r, scope, plan)
	if baseline[0].target != r.Target || baseline[1].target.Name != "z-healthy" || baseline[2].target.Name != "a-healthy" || baseline[3].target.Name != "b-unhealthy" || baseline[4].name != "related_resources" {
		t.Fatal(baseline)
	}
	r.RetrievalStrategy = Priority
	priority := planCalls(r, scope, plan)
	if priority[0].target != r.Target || priority[1].target.Name != "b-unhealthy" || priority[2].target.Name != "a-healthy" || priority[2].reason != "comparison_status" {
		t.Fatal(priority)
	}
	for _, call := range priority {
		if _, ok := scope.UIDs[call.target.ID()]; !ok {
			t.Fatal("scope expansion", call)
		}
		if call.name == "logs" || call.name == "delete_pod" {
			t.Fatal("unauthorized tool", call)
		}
	}
	// Input ordering has no effect on the priority strategy's tie breaks.
	scope.Resources[1], scope.Resources[3] = scope.Resources[3], scope.Resources[1]
	if !reflect.DeepEqual(priority, planCalls(r, scope, []string{"metrics", "events", "resource_status"})) {
		t.Fatal("nondeterministic priority order")
	}
}

func TestRetrievalSameLimitsAndTraceForBothStrategies(t *testing.T) {
	for _, strategy := range []string{StatusFirst, Priority} {
		t.Run(strategy, func(t *testing.T) {
			s, r, scope := retrievalFixture(t)
			r.RetrievalStrategy, r.MaxToolCalls = strategy, 2
			out, report := collect(t, s, r, scope, []string{"resource_status", "events", "metrics"}, 4096)
			if report.AttemptedCalls != 2 || report.StopReason != "tool_call_limit" || len(out) != 3 || out[2].Tool != "collection_limits" {
				t.Fatal(report, out)
			}
			if report.Records[2].Attempted || report.Records[2].OmissionReason != "tool_call_limit" {
				t.Fatal(report)
			}
			if strategy == Priority && out[1].Target.Name != "b-unhealthy" {
				t.Fatal("missed early affected peer", out)
			}
			if strategy == StatusFirst && out[1].Target.Name != "z-healthy" {
				t.Fatal("changed baseline ordering", out)
			}
		})
	}
}

func TestRetrievalAccountsFullSerializedEvidenceAndTruncatesOversizedData(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	r := request()
	r.MaxToolCalls = 1
	u, _ := s.registry.Store.Get("Pod", "team", "app")
	containers := []any{}
	for i := 0; i < 10; i++ {
		containers = append(containers, map[string]any{"name": "container", "image": strings.Repeat("i", 2000)})
	}
	u.Object["spec"] = map[string]any{"containers": containers}
	s.registry.Store.Upsert("Pod", u)
	scope, err := s.registry.Scope(policy.Operator(), r.Target, false)
	if err != nil {
		t.Fatal(err)
	}
	out, report := collect(t, s, r, scope, []string{"resource_status"}, 2048)
	if len(out) != 2 || report.Records[0].Outcome != "truncated" || report.Records[0].ReturnedBytes <= report.Records[0].IncludedBytes || report.StopReason != "evidence_budget" || strings.Contains(string(out[0].Data), strings.Repeat("i", 100)) {
		t.Fatal(report, out)
	}
	// Results whose provenance cannot fit are omitted without losing the marker.
	out, report = collect(t, s, r, scope, []string{"resource_status", "logs"}, 512)
	if report.AttemptedCalls > 1 || len(out) != 1 || out[0].Tool != "collection_limits" {
		t.Fatal(report, out)
	}
	// Once even a minimal entry cannot fit, no tool is invoked.
	u.SetName(strings.Repeat("x", 100))
	s.registry.Store.Upsert("Pod", u)
	r.Target.Name = u.GetName()
	scope, err = s.registry.Scope(policy.Operator(), r.Target, false)
	if err != nil {
		t.Fatal(err)
	}
	_, report = collect(t, s, r, scope, []string{"resource_status"}, 512)
	if report.AttemptedCalls != 0 || report.Records[0].OmissionReason != "evidence_budget" {
		t.Fatal(report)
	}
}

func TestRetrievalReportsDeniedCallsWithoutLeakingErrors(t *testing.T) {
	s, r, scope := retrievalFixture(t)
	var report evidence.Retrieval
	out, err := s.collectEvidence(context.Background(), policy.Principal{}, r, scope, []string{"resource_status"}, nil, 8192, func(event string, value any) error {
		if event == "retrieval" {
			report = value.(evidence.Retrieval)
		}
		return nil
	})
	if err != nil || len(out) == 0 {
		t.Fatal(err)
	}
	for _, record := range report.Records {
		if record.Attempted && record.ErrorCode != "forbidden" {
			t.Fatal(record)
		}
	}
	for _, entry := range out {
		if !strings.Contains(string(entry.Data), `"status":"unavailable"`) {
			t.Fatal(entry)
		}
	}
}

func TestRetrievalCancellationAndStreamFailuresStopWork(t *testing.T) {
	s, r, scope := retrievalFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var report evidence.Retrieval
	_, err := s.collectEvidence(ctx, policy.Operator(), r, scope, []string{"resource_status", "events"}, nil, 8192, func(event string, value any) error {
		if event == "progress" {
			cancel()
		}
		if event == "retrieval" {
			report = value.(evidence.Retrieval)
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || report.StopReason != "cancelled" || report.AttemptedCalls != 1 || len(report.Records) != report.PlannedCalls {
		t.Fatal(err, report)
	}
	sentinel := errors.New("client disconnected")
	_, err = s.collectEvidence(context.Background(), policy.Operator(), r, scope, []string{"resource_status"}, nil, 8192, func(event string, value any) error {
		if event == "progress" {
			return sentinel
		}
		if event == "retrieval" {
			report = value.(evidence.Retrieval)
		}
		return nil
	})
	if !errors.Is(err, sentinel) || report.StopReason != "stream_error" || report.AttemptedCalls != 0 {
		t.Fatal(err, report)
	}
}

func TestPriorityRevalidatesChangedVersionsOnceWithinTheSameLimits(t *testing.T) {
	for _, limit := range []int{2, 8} {
		s, _ := testService(t)
		r := request()
		r.RetrievalStrategy, r.MaxToolCalls = Priority, limit
		scope, _ := s.registry.Scope(policy.Operator(), r.Target, false)
		var report evidence.Retrieval
		_, err := s.collectEvidence(context.Background(), policy.Operator(), r, scope, []string{"resource_status", "events", "health_findings", "metrics"}, nil, 16384, func(event string, value any) error {
			if event == "evidence" {
				u, _ := s.registry.Store.Get("Pod", "team", "app")
				u.SetResourceVersion("after-" + value.(tools.Evidence).ID)
				s.registry.Store.Upsert("Pod", u)
			}
			if event == "retrieval" {
				report = value.(evidence.Retrieval)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		refreshes := 0
		for _, record := range report.Records {
			if record.SelectionReason == "version_revalidation" {
				refreshes++
				if limit == 2 && record.Attempted {
					t.Fatal("refresh exceeded call limit", report)
				}
				if limit == 8 && (!record.Attempted || record.EvidenceID == "") {
					t.Fatal("missing authorized refresh", report)
				}
			}
		}
		if refreshes != 1 || report.AttemptedCalls > limit {
			t.Fatal(report)
		}
		s.Close()
	}
}

func TestRetrievalReportsRegistryOutputLimits(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	r := request()
	u, _ := s.registry.Store.Get("Pod", "team", "app")
	containers := []any{}
	for i := 0; i < 40; i++ {
		containers = append(containers, map[string]any{"name": "app", "image": strings.Repeat("i", 2000)})
	}
	u.Object["spec"] = map[string]any{"containers": containers}
	s.registry.Store.Upsert("Pod", u)
	scope, _ := s.registry.Scope(policy.Operator(), r.Target, false)
	_, report := collect(t, s, r, scope, []string{"resource_status"}, 4096)
	if report.StopReason != "tool_output_limit" || report.Records[0].OmissionReason != "tool_output_limit" || report.Records[0].Outcome != "truncated" {
		t.Fatal(report)
	}
}

func TestRetrievalOptionsValidateBeforeUse(t *testing.T) {
	for _, change := range []func(*Investigation){
		func(r *Investigation) { r.RetrievalStrategy = "shell" },
		func(r *Investigation) { r.MaxToolCalls = -1 },
		func(r *Investigation) { r.MaxToolCalls = 24 },
		func(r *Investigation) { r.EvidenceBudgetBytes = 511 },
		func(r *Investigation) { r.EvidenceBudgetBytes = 32769 },
	} {
		r := request()
		change(&r)
		if r.Validate() == nil {
			t.Fatal("invalid retrieval options accepted", r)
		}
	}
}

func TestRequestedEvidenceBudgetCannotIncreaseContextAllowance(t *testing.T) {
	s, _ := testService(t)
	defer s.Close()
	r := request()
	r.EvidenceBudgetBytes = 32768
	r.RetrievalStrategy = Priority
	var report evidence.Retrieval
	err := s.Investigate(context.Background(), policy.Operator(), r, func(event string, value any) error {
		if event == "retrieval" {
			report = value.(evidence.Retrieval)
		}
		return nil
	})
	if err != nil || report.ByteBudget >= 32768 || report.ByteBudget <= 512 {
		t.Fatal(err, report)
	}
}
