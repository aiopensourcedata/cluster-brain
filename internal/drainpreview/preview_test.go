package drainpreview

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func object(raw string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	if err := u.UnmarshalJSON([]byte(raw)); err != nil {
		panic(err)
	}
	return u
}

func TestBuildDrainPreviewClassifiesPodsAndMatchesBudgets(t *testing.T) {
	objects := []*unstructured.Unstructured{
		object(`{"kind":"Node","metadata":{"name":"worker-a"},"status":{"conditions":[{"type":"Ready","status":"True"}]}}`),
		object(`{"kind":"Pod","metadata":{"name":"web","namespace":"apps","uid":"web","labels":{"app":"web"},"ownerReferences":[{"kind":"ReplicaSet","name":"web-rs","uid":"rs"}]},"spec":{"nodeName":"worker-a","containers":[{"name":"web"}],"volumes":[{"name":"scratch","emptyDir":{}},{"name":"data","persistentVolumeClaim":{"claimName":"data"}}]},"status":{"phase":"Running"}}`),
		object(`{"kind":"Pod","metadata":{"name":"agent","namespace":"apps","uid":"agent","ownerReferences":[{"kind":"DaemonSet","name":"node-agent","uid":"ds"}]},"spec":{"nodeName":"worker-a"},"status":{"phase":"Running"}}`),
		object(`{"kind":"Pod","metadata":{"name":"static","namespace":"apps","uid":"static","annotations":{"kubernetes.io/config.mirror":"mirror-hash"}},"spec":{"nodeName":"worker-a"},"status":{"phase":"Running"}}`),
		object(`{"kind":"PodDisruptionBudget","metadata":{"name":"web-budget","namespace":"apps"},"spec":{"selector":{"matchLabels":{"app":"web"}}},"status":{"disruptionsAllowed":0}}`),
		object(`{"kind":"PersistentVolumeClaim","metadata":{"name":"data","namespace":"apps"},"spec":{"volumeName":"local-data"},"status":{"phase":"Bound"}}`),
		object(`{"kind":"PersistentVolume","metadata":{"name":"local-data"},"spec":{"local":{"path":"/host/private-path"}}}`),
	}
	result, found := Build(objects, "worker-a", map[string]bool{"Pod": true, "PodDisruptionBudget": true, "Node": true, "PersistentVolumeClaim": true, "PersistentVolume": true})
	if !found {
		t.Fatal("expected Node to exist")
	}
	if result.TotalPods != 3 || result.Evictable != 1 || result.Skipped != 2 || result.Unmanaged != 0 || result.Partial {
		t.Fatalf("unexpected preview summary: %+v", result)
	}
	if len(result.Pods) != 3 || result.Pods[0].Resource.Name != "agent" || !strings.Contains(result.Pods[0].Disposition, "--ignore-daemonsets") {
		t.Fatalf("Pod results are not stably sorted/classified: %+v", result.Pods)
	}
	if result.Pods[2].Resource.Name != "web" || len(result.Pods[2].Warnings) != 2 || len(result.Pods[2].PDBs) != 1 {
		t.Fatalf("emptyDir or matching PDB evidence missing: %+v", result.Pods[2])
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "/host/private-path") {
		t.Fatal("local PV path leaked into drain preview")
	}
	if len(result.Budgets) != 1 || result.Budgets[0].MatchingPods != 1 || result.Budgets[0].DisruptionsAllowed != 0 || !result.Budgets[0].AllowanceKnown {
		t.Fatalf("PDB allowance was not reported: %+v", result.Budgets)
	}
	if _, found := Build(objects, "missing", nil); found {
		t.Fatal("missing Node should not produce a preview")
	}
}

func TestPDBBudgetCountsNonEvictableMatchingPods(t *testing.T) {
	objects := []*unstructured.Unstructured{
		object(`{"kind":"Node","metadata":{"name":"worker-a"}}`),
		object(`{"kind":"Pod","metadata":{"name":"agent","namespace":"apps","uid":"agent","labels":{"app":"agent"},"ownerReferences":[{"kind":"DaemonSet","name":"node-agent","uid":"ds"}]},"spec":{"nodeName":"worker-a"},"status":{"phase":"Running"}}`),
		object(`{"kind":"PodDisruptionBudget","metadata":{"name":"agent-budget","namespace":"apps"},"spec":{"selector":{"matchLabels":{"app":"agent"}}},"status":{"disruptionsAllowed":1}}`),
	}
	result, found := Build(objects, "worker-a", map[string]bool{"Pod": true, "PodDisruptionBudget": true, "Node": true, "PersistentVolumeClaim": true, "PersistentVolume": true})
	if !found || result.Skipped != 1 || len(result.Budgets) != 1 || result.Budgets[0].MatchingPods != 1 {
		t.Fatalf("non-evictable Pod was not counted toward its PDB: %+v", result)
	}
}

func TestDrainPreviewPartialIncludesNodeAndStorageSync(t *testing.T) {
	objects := []*unstructured.Unstructured{object(`{"kind":"Node","metadata":{"name":"worker-a"}}`)}
	result, found := Build(objects, "worker-a", map[string]bool{"Pod": true, "PodDisruptionBudget": true})
	if !found || !result.Partial {
		t.Fatalf("unsynced Node/storage inventory was not marked partial: %+v", result)
	}
}

func TestBuildDrainPreviewMarksUnmanagedAndUnsyncedInventory(t *testing.T) {
	objects := []*unstructured.Unstructured{
		object(`{"kind":"Node","metadata":{"name":"worker-b"}}`),
		object(`{"kind":"Pod","metadata":{"name":"loose","namespace":"apps"},"spec":{"nodeName":"worker-b"},"status":{"phase":"Running"}}`),
	}
	result, found := Build(objects, "worker-b", nil)
	if !found || !result.Partial || result.Unmanaged != 1 || result.Evictable != 0 || result.Pods[0].Disposition != "unmanaged Pod (drain may require force)" {
		t.Fatalf("unmanaged Pod or partial inventory was not made explicit: %+v", result)
	}
}

func TestBuildDrainPreviewCapsPodDetailsButKeepsClusterCounts(t *testing.T) {
	objects := []*unstructured.Unstructured{object(`{"kind":"Node","metadata":{"name":"worker-c"}}`)}
	for i := 0; i < maxPreviewPods+5; i++ {
		pod := object(`{"kind":"Pod","metadata":{"name":"pod","namespace":"apps","ownerReferences":[{"kind":"ReplicaSet","name":"rs","uid":"rs"}]},"spec":{"nodeName":"worker-c"},"status":{"phase":"Running"}}`)
		pod.SetName(fmt.Sprintf("pod-%03d", i))
		objects = append(objects, pod)
	}
	result, found := Build(objects, "worker-c", map[string]bool{"Pod": true, "PodDisruptionBudget": true})
	if !found || !result.Truncated || result.TotalPods != maxPreviewPods+5 || len(result.Pods) != maxPreviewPods || result.Evictable != maxPreviewPods+5 {
		t.Fatalf("Pod details were not bounded independently from counts: %+v", result)
	}
}
