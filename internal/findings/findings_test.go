package findings

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func object(kind, name string, status map[string]interface{}) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]interface{}{"kind": kind, "metadata": map[string]interface{}{"name": name, "namespace": "team", "uid": name, "resourceVersion": "42"}, "status": status}}
	return u
}
func TestContainerAndWorkloadFindings(t *testing.T) {
	for _, tc := range []struct {
		kind, code string
		status     map[string]interface{}
	}{
		{"Pod", "container_crash_loop", map[string]interface{}{"containerStatuses": []interface{}{map[string]interface{}{"name": "app", "state": map[string]interface{}{"waiting": map[string]interface{}{"reason": "CrashLoopBackOff", "message": "SECRET-SENTINEL"}}}}}},
		{"Pod", "image_pull_failure", map[string]interface{}{"initContainerStatuses": []interface{}{map[string]interface{}{"name": "init", "state": map[string]interface{}{"waiting": map[string]interface{}{"reason": "ErrImagePull"}}}}}},
		{"Pod", "oom_killed", map[string]interface{}{"containerStatuses": []interface{}{map[string]interface{}{"name": "app", "state": map[string]interface{}{"terminated": map[string]interface{}{"reason": "OOMKilled"}}}}}},
		{"Pod", "previous_oom_kill", map[string]interface{}{"containerStatuses": []interface{}{map[string]interface{}{"name": "app", "lastState": map[string]interface{}{"terminated": map[string]interface{}{"reason": "OOMKilled"}}}}}},
		{"Pod", "pod_unschedulable", map[string]interface{}{"phase": "Pending", "conditions": []interface{}{map[string]interface{}{"type": "PodScheduled", "status": "False", "reason": "Unschedulable", "message": "SECRET-SENTINEL"}}}},
		{"Pod", "pod_failed", map[string]interface{}{"phase": "Failed"}},
		{"Deployment", "rollout_failed", map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}}}},
		{"Job", "job_failed", map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Failed", "status": "True"}}}},
		{"Node", "node_not_ready", map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "Unknown"}}}},
	} {
		t.Run(tc.code, func(t *testing.T) {
			items := Scan([]*unstructured.Unstructured{object(tc.kind, "app", tc.status)}, nil, time.Now())
			if len(items) != 1 || items[0].Code != tc.code || items[0].Resource.Version != "42" || len(items[0].NextSteps) == 0 {
				t.Fatalf("unexpected findings: %+v", items)
			}
			raw, _ := json.Marshal(items)
			if strings.Contains(string(raw), "SECRET-SENTINEL") {
				t.Fatal("free-text message leaked")
			}
		})
	}
}

func TestPendingReasonUsesCurrentPodSchedulerEvents(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	pod := object("Pod", "waiting", map[string]interface{}{
		"phase":      "Pending",
		"conditions": []interface{}{map[string]interface{}{"type": "PodScheduled", "status": "False", "reason": "Unschedulable"}},
	})
	pod.SetUID("pod-uid")
	makeEvent := func(name, uid, message string) *unstructured.Unstructured {
		event := object("Event", name, nil)
		event.SetUID(types.UID("event-" + name))
		event.Object["regarding"] = map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": uid}
		event.Object["type"] = "Warning"
		event.Object["reason"] = "FailedScheduling"
		event.Object["note"] = message
		event.Object["series"] = map[string]interface{}{"count": int64(3), "lastObservedTime": now.Format(time.RFC3339Nano)}
		return event
	}
	current := makeEvent("current", "pod-uid", "0/2 nodes available: 1 Insufficient cpu, 1 node(s) had untolerated taint dedicated=ops:NoSchedule; token=private-value")
	old := makeEvent("old", "old-pod-uid", "Insufficient memory")
	unrelated := makeEvent("unrelated", "another-pod-uid", "Insufficient memory")
	items := Scan([]*unstructured.Unstructured{pod, current, old, unrelated}, nil, now)
	if len(items) != 1 || items[0].Code != "pod_unschedulable" {
		t.Fatalf("expected one scheduling finding, got %+v", items)
	}
	finding := items[0]
	if len(finding.PendingBlockers) != 2 || finding.PendingBlockers[0].Code != "insufficient_cpu" || finding.PendingBlockers[1].Code != "untolerated_taint" {
		t.Fatalf("unexpected blockers: %+v", finding.PendingBlockers)
	}
	for _, blocker := range finding.PendingBlockers {
		if len(blocker.Evidence) != 1 || blocker.Evidence[0].EventID != "event-current" || blocker.Evidence[0].Count != 3 || blocker.Evidence[0].Reason != "FailedScheduling" {
			t.Fatalf("missing event citation: %+v", blocker)
		}
	}
	raw, _ := json.Marshal(finding)
	if strings.Contains(string(raw), "private-value") {
		t.Fatal("scheduler event credential-like text was not sanitized")
	}
	if !strings.Contains(string(raw), "Compare Pod requests") || !strings.Contains(string(raw), "Check node taints") {
		t.Fatalf("finding is missing specific next steps: %s", raw)
	}
}

func TestPendingReasonAcceptsLegacyEventsAndKeepsGenericFallback(t *testing.T) {
	now := time.Now()
	pod := object("Pod", "waiting", map[string]interface{}{"phase": "Pending"})
	pod.SetUID("pod-uid")
	event := object("Event", "legacy", nil)
	event.Object["involvedObject"] = map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": "pod-uid"}
	event.Object["type"] = "Warning"
	event.Object["reason"] = "FailedScheduling"
	event.Object["message"] = "0/1 nodes are available: Insufficient memory"
	items := Scan([]*unstructured.Unstructured{pod, event}, nil, now)
	if len(items) != 1 || len(items[0].PendingBlockers) != 1 || items[0].PendingBlockers[0].Code != "insufficient_memory" {
		t.Fatalf("legacy event was not explained: %+v", items)
	}

	oldPending := object("Pod", "old-pending", map[string]interface{}{"phase": "Pending"})
	oldPending.SetCreationTimestamp(metav1.NewTime(now.Add(-3 * time.Minute)))
	items = Scan([]*unstructured.Unstructured{oldPending}, nil, now)
	if len(items) != 1 || items[0].Code != "pod_pending" || len(items[0].PendingBlockers) != 0 {
		t.Fatalf("generic pending fallback changed: %+v", items)
	}
}

func TestNoPrematureOrStaleStateFindings(t *testing.T) {
	now := time.Now()
	pending := object("Pod", "pending", map[string]interface{}{"phase": "Pending"})
	pending.SetCreationTimestamp(metav1.NewTime(now.Add(-time.Minute)))
	deployment := object("Deployment", "rolling", map[string]interface{}{"observedGeneration": int64(1), "conditions": []interface{}{map[string]interface{}{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}}})
	deployment.SetGeneration(2)
	completed := object("Pod", "completed", map[string]interface{}{"phase": "Succeeded", "containerStatuses": []interface{}{map[string]interface{}{"state": map[string]interface{}{"terminated": map[string]interface{}{"reason": "Completed"}}}}})
	deleting := object("Pod", "deleting", map[string]interface{}{"phase": "Failed"})
	deleting.SetDeletionTimestamp(&metav1.Time{Time: now})
	if items := Scan([]*unstructured.Unstructured{pending, deployment, completed, deleting}, nil, now); len(items) != 0 {
		t.Fatal(items)
	}
	pending.SetCreationTimestamp(metav1.NewTime(now.Add(-3 * time.Minute)))
	if items := Scan([]*unstructured.Unstructured{pending}, nil, now); len(items) != 1 || items[0].Code != "pod_pending" {
		t.Fatal(items)
	}
}
func TestServiceEndpointReadinessAndSync(t *testing.T) {
	service := object("Service", "web", nil)
	service.Object["spec"] = map[string]interface{}{"selector": map[string]interface{}{"app": "web"}}
	slice := object("EndpointSlice", "slice", nil)
	slice.SetLabels(map[string]string{"kubernetes.io/service-name": "web"})
	synced := map[string]bool{"Service": true, "EndpointSlice": true}
	for _, tc := range []struct {
		name      string
		endpoints []interface{}
		want      int
	}{
		{"empty", []interface{}{}, 1},
		{"ready", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}, "conditions": map[string]interface{}{"ready": true}}}, 0},
		{"omitted ready", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}}}, 0},
		{"not ready", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}, "conditions": map[string]interface{}{"ready": false}}}, 1},
		{"terminating", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}, "conditions": map[string]interface{}{"ready": true, "terminating": true}}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slice.Object["endpoints"] = tc.endpoints
			if got := Scan([]*unstructured.Unstructured{service, slice}, synced, time.Now()); len(got) != tc.want {
				t.Fatal(got)
			}
		})
	}
	if got := Scan([]*unstructured.Unstructured{service}, nil, time.Now()); len(got) != 0 {
		t.Fatal("incomplete inventory reported missing endpoints")
	}
	service.Object["spec"] = map[string]interface{}{"type": "ExternalName", "selector": map[string]interface{}{"app": "web"}}
	if got := Scan([]*unstructured.Unstructured{service}, synced, time.Now()); len(got) != 0 {
		t.Fatal(got)
	}
}
func TestStableOrderingAndPagination(t *testing.T) {
	a := object("Pod", "z", map[string]interface{}{"phase": "Failed"})
	b := object("Pod", "a", map[string]interface{}{"phase": "Failed"})
	items := Scan([]*unstructured.Unstructured{a, b}, nil, time.Now())
	if items[0].Resource.Name != "a" {
		t.Fatal(items)
	}
	page := Page(items, true, 1, 1)
	if page.Total != 2 || len(page.Items) != 1 || !page.Partial || page.Items[0].Resource.Name != "z" {
		t.Fatal(page)
	}
	if page = Page(items, false, 1, 100); len(page.Items) != 0 {
		t.Fatal(page)
	}
}
