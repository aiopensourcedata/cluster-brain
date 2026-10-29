package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func owned(kind, name, uid, ownerKind, ownerName, ownerUID string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]interface{}{"kind": kind, "metadata": map[string]interface{}{"namespace": "team", "name": name, "uid": uid, "resourceVersion": "1"}, "status": map[string]interface{}{"phase": "Pending"}}}
	if ownerUID != "" {
		_ = unstructured.SetNestedSlice(u.Object, []interface{}{map[string]interface{}{"kind": ownerKind, "name": ownerName, "uid": ownerUID, "apiVersion": "apps/v1"}}, "metadata", "ownerReferences")
	}
	return u
}
func scopeFixture() *Registry {
	registry := &Registry{Store: cluster.New()}
	for _, u := range []*unstructured.Unstructured{
		owned("Deployment", "web", "deployment", "", "", ""),
		owned("ReplicaSet", "web-rs", "rs", "Deployment", "web", "deployment"),
		owned("Pod", "web-pod", "pod", "ReplicaSet", "web-rs", "rs"),
		owned("Service", "web", "service", "", "", ""),
		owned("EndpointSlice", "web-endpoints", "slice", "Service", "web", "service"),
	} {
		registry.Store.Upsert(u.GetKind(), u)
	}
	for _, u := range registry.Store.Objects() {
		if u.GetKind() == "Service" {
			u.Object["spec"] = map[string]interface{}{"selector": map[string]interface{}{"app": "web"}}
		}
		if u.GetKind() == "Pod" {
			u.SetLabels(map[string]string{"app": "web"})
			u.Object["spec"] = map[string]interface{}{"containers": []interface{}{map[string]interface{}{"name": "app", "env": []interface{}{map[string]interface{}{"name": "PASSWORD", "valueFrom": map[string]interface{}{"secretKeyRef": map[string]interface{}{"name": "private-secret", "key": "password"}}}}}}}
		}
		if u.GetKind() == "EndpointSlice" {
			u.SetLabels(map[string]string{"kubernetes.io/service-name": "web"})
			u.Object["endpoints"] = []interface{}{map[string]interface{}{"targetRef": map[string]interface{}{"kind": "Pod", "name": "web-pod", "uid": "pod"}}}
		}
		registry.Store.Upsert(u.GetKind(), u)
	}
	return registry
}

func TestSnapshotScopeUsesExplicitCollectionState(t *testing.T) {
	registry := scopeFixture()
	registry.SnapshotKinds = map[string]bool{
		"Deployment": true, "ReplicaSet": true, "Pod": true,
		"Service": true, "EndpointSlice": true,
	}
	scope, err := registry.Scope(policy.Operator(), Target{Kind: "Deployment", Namespace: "team", Name: "web"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if scope.Partial {
		t.Fatal("complete one-shot collection was marked partial because no informer ran")
	}
	e, err := registry.Execute(context.Background(), policy.Operator(), "resource_status", scope.Root, false)
	if err != nil {
		t.Fatal(err)
	}
	var data map[string]interface{}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		t.Fatal(err)
	}
	inventory, ok := data["inventory"].(map[string]interface{})
	if !ok || inventory["sourceMode"] != "bounded_one_shot_snapshot" || inventory["collectionComplete"] != true {
		t.Fatalf("snapshot status did not report explicit collection semantics: %#v", data["inventory"])
	}
	if _, exists := inventory["initialSyncComplete"]; exists {
		t.Fatal("one-shot snapshot was labeled with informer synchronization state")
	}
}
func TestScopeFollowsOnlyConfirmedSameNamespaceRelationships(t *testing.T) {
	registry := scopeFixture()
	root := Target{Kind: "Deployment", Namespace: "team", Name: "web"}
	selectorOnly := owned("Pod", "selector-only", "unowned", "", "", "")
	selectorOnly.SetLabels(map[string]string{"app": "web"})
	registry.Store.Upsert("Pod", selectorOnly)
	wrongUID := owned("Pod", "wrong-uid", "wrong", "ReplicaSet", "web-rs", "stale-rs")
	registry.Store.Upsert("Pod", wrongUID)
	other := owned("Pod", "other", "other", "ReplicaSet", "web-rs", "rs")
	other.SetNamespace("other")
	registry.Store.Upsert("Pod", other)
	scope, err := registry.Scope(policy.Operator(), root, true)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, resource := range scope.Resources {
		ids[resource.ID] = true
	}
	for _, id := range []string{"Deployment/team/web", "ReplicaSet/team/web-rs", "Pod/team/web-pod", "Service/team/web"} {
		if !ids[id] {
			t.Fatal("missing confirmed relative", id, scope)
		}
	}
	for _, id := range []string{"Pod/team/selector-only", "Pod/team/wrong-uid", "Pod/other/other", "Secret/team/private-secret"} {
		if ids[id] {
			t.Fatal("scope expanded through unverified relationship", id)
		}
	}
	for _, edge := range scope.Relationships {
		if edge.Confidence != "confirmed" {
			t.Fatal(edge)
		}
	}
	if scope.Resources[0].ID != root.ID() || len(scope.Version) != 64 {
		t.Fatal(scope)
	}
	single, err := registry.Scope(policy.Operator(), root, false)
	if err != nil || len(single.Resources) != 1 {
		t.Fatal(single, err)
	}
	if _, err := registry.Scope(policy.Principal{}, root, true); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}
func TestScopeIsBoundedAndFingerprintTracksIdentity(t *testing.T) {
	registry := scopeFixture()
	root := Target{Kind: "Deployment", Namespace: "team", Name: "web"}
	first, _ := registry.Scope(policy.Operator(), root, true)
	u, _ := registry.Find(policy.Operator(), Target{Kind: "Pod", Namespace: "team", Name: "web-pod"})
	u.Object["status"] = map[string]interface{}{"phase": "Running"}
	u.SetResourceVersion("2")
	registry.Store.Upsert("Pod", u)
	unchanged, _ := registry.Scope(policy.Operator(), root, true)
	if first.Version != unchanged.Version {
		t.Fatal("routine status update invalidates consent")
	}
	for i := 0; i < 20; i++ {
		u := owned("Pod", fmt.Sprintf("pod-%02d", i), fmt.Sprintf("uid-%d", i), "ReplicaSet", "web-rs", "rs")
		registry.Store.Upsert("Pod", u)
	}
	scope, _ := registry.Scope(policy.Operator(), root, true)
	if len(scope.Resources) != MaxScopeResources || !scope.Truncated {
		t.Fatal(scope)
	}
	if scope.Version == first.Version {
		t.Fatal("scope changes did not invalidate consent")
	}
	target := Target{Kind: "Pod", Namespace: "team", Name: "pod-00"}
	u, _ = registry.Find(policy.Operator(), target)
	u.SetUID("recreated")
	registry.Store.Upsert("Pod", u)
	if _, err := registry.ExecuteInScope(context.Background(), policy.Operator(), "resource_status", target, scope, false); !errors.Is(err, ErrScopeChanged) {
		t.Fatal("recreated target accepted", err)
	}
	if _, err := registry.ExecuteInScope(context.Background(), policy.Operator(), "resource_status", Target{Kind: "Node", Name: "unapproved"}, scope, false); !errors.Is(err, ErrForbidden) {
		t.Fatal("unapproved target accepted", err)
	}
}
func TestScopeEvidenceCannotExposeUnapprovedNeighborsOrSecrets(t *testing.T) {
	registry := scopeFixture()
	root := Target{Kind: "Deployment", Namespace: "team", Name: "web"}
	scope, _ := registry.Scope(policy.Operator(), root, true)
	evidence, err := registry.ExecuteInScope(context.Background(), policy.Operator(), "related_resources", root, scope, false, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(evidence.Data), "private-secret") {
		t.Fatal("unapproved reference in context")
	}
	var data map[string]interface{}
	if json.Unmarshal(evidence.Data, &data) != nil || len(data["resources"].([]interface{})) != len(scope.Resources) {
		t.Fatal(string(evidence.Data))
	}
	if _, err := registry.ExecuteInScope(context.Background(), policy.Operator(), "logs", Target{Kind: "Pod", Namespace: "team", Name: "web-pod"}, scope, false); !errors.Is(err, ErrForbidden) {
		t.Fatal("logs did not require explicit consent", err)
	}
}

func TestStaleEndpointSliceDoesNotExpandRecreatedService(t *testing.T) {
	registry := scopeFixture()
	service, _ := registry.Find(policy.Operator(), Target{Kind: "Service", Namespace: "team", Name: "web"})
	service.SetUID("recreated-service")
	registry.Store.Upsert("Service", service)
	scope, err := registry.Scope(policy.Operator(), Target{Kind: "Service", Namespace: "team", Name: "web"}, true)
	if err != nil || len(scope.Resources) != 1 {
		t.Fatal("stale endpoint slice expanded Service scope", scope, err)
	}
}
func TestScopedRolloutDoesNotReadUnapprovedReplicaSets(t *testing.T) {
	registry := scopeFixture()
	root := Target{Kind: "Deployment", Namespace: "team", Name: "web"}
	scope, _ := registry.Scope(policy.Operator(), root, true)
	registry.Store.Upsert("ReplicaSet", owned("ReplicaSet", "new-unapproved-set", "new-rs", "Deployment", "web", "deployment"))
	evidence, err := registry.ExecuteInScope(context.Background(), policy.Operator(), "rollout", root, scope, false)
	if err != nil || strings.Contains(string(evidence.Data), "new-unapproved-set") {
		t.Fatal(string(evidence.Data), err)
	}
}

func TestScopePreviewBoundsLargeWorkloadMetadata(t *testing.T) {
	registry := scopeFixture()
	pod, _ := registry.Find(policy.Operator(), Target{Kind: "Pod", Namespace: "team", Name: "web-pod"})
	_ = unstructured.SetNestedSlice(pod.Object, []interface{}{map[string]interface{}{"name": "app", "image": strings.Repeat("oversized-image-", 65536)}}, "spec", "containers")
	registry.Store.Upsert("Pod", pod)
	scope, err := registry.Scope(policy.Operator(), Target{Kind: "Deployment", Namespace: "team", Name: "web"}, true)
	if err != nil {
		t.Fatal(err)
	}
	public, err := scope.Public()
	if err != nil || len(public) > 64<<10 || strings.Contains(string(public), "oversized-image-") {
		t.Fatal("scope preview exceeded its metadata bound", len(public), err)
	}
}
