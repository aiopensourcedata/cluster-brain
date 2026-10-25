package findings

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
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
