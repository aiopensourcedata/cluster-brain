package api

import (
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"strings"
	"testing"
)

func TestHealthFindingsAPI(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	for _, ns := range []string{"a", "b"} {
		s.Store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "failed", "namespace": ns, "resourceVersion": "5"}, "spec": map[string]interface{}{"password": "SECRET-SENTINEL"}, "status": map[string]interface{}{"phase": "Failed"}}})
	}
	if r := call(s, "GET", "/api/v1/findings", nil, false); r.Code != 401 {
		t.Fatal(r.Code)
	}
	for _, query := range []string{"limit=0", "limit=201", "offset=-1", "severity=unknown", "namespace=Invalid", "kind=Secret"} {
		if r := call(s, "GET", "/api/v1/findings?"+query, nil, true); r.Code != 400 {
			t.Fatal(query, r.Code)
		}
	}
	r := call(s, "GET", "/api/v1/findings?namespace=a&severity=critical&limit=1", nil, true)
	var result findings.Result
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil || r.Code != 200 || result.Total != 1 || len(result.Items) != 1 || result.Items[0].Resource.Namespace != "a" || !result.Partial {
		t.Fatal(r.Body, err)
	}
	if strings.Contains(r.Body.String(), "SECRET-SENTINEL") {
		t.Fatal("spec leaked")
	}
	r = call(s, "GET", "/api/v1/overview?namespace=b", nil, true)
	var overview struct{ Findings findings.Result }
	if err := json.Unmarshal(r.Body.Bytes(), &overview); err != nil || overview.Findings.Total != 1 || overview.Findings.Items[0].Resource.Namespace != "b" {
		t.Fatal(r.Body, err)
	}
	if r = call(s, "POST", "/api/v1/findings", nil, true); r.Code != 405 {
		t.Fatal(r.Code)
	}
}

func TestPendingSchedulerEvidenceIsReturnedWithoutCredentialText(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	pod := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata":   map[string]interface{}{"name": "waiting", "namespace": "team", "uid": "pod-uid"},
		"status": map[string]interface{}{
			"phase":      "Pending",
			"conditions": []interface{}{map[string]interface{}{"type": "PodScheduled", "status": "False", "reason": "Unschedulable"}},
		},
	}}
	event := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "events.k8s.io/v1",
		"kind":       "Event",
		"metadata":   map[string]interface{}{"name": "waiting.123", "namespace": "team", "uid": "event-uid"},
		"regarding":  map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": "pod-uid"},
		"type":       "Warning",
		"reason":     "FailedScheduling",
		"note":       "0/1 nodes are available: 1 Insufficient cpu; token=private-scheduler-value",
		"series":     map[string]interface{}{"count": int64(2), "lastObservedTime": "2026-10-28T12:00:00Z"},
	}}
	s.Store.Upsert("Pod", pod)
	s.Store.Upsert("Event", event)
	r := call(s, "GET", "/api/v1/findings?namespace=team", nil, true)
	var result findings.Result
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil || r.Code != 200 || result.Total != 1 {
		t.Fatal(r.Body, err)
	}
	blockers := result.Items[0].PendingBlockers
	if len(blockers) != 1 || blockers[0].Code != "insufficient_cpu" || len(blockers[0].Evidence) != 1 || blockers[0].Evidence[0].Count != 2 {
		t.Fatalf("scheduler evidence was not exposed: %+v", result.Items[0])
	}
	if strings.Contains(r.Body.String(), "private-scheduler-value") || !strings.Contains(r.Body.String(), "[REDACTED]") {
		t.Fatal("event message was not sanitized at the findings boundary", r.Body)
	}
}
