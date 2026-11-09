// Package drainpreview builds a read-only estimate of a Node drain from cached
// Kubernetes objects. It never invokes the eviction API.
package drainpreview

import (
	"sort"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
)

const maxPreviewPods = 200

type Pod struct {
	Resource    inventory.Resource `json:"resource"`
	Disposition string             `json:"disposition"`
	Warnings    []string           `json:"warnings,omitempty"`
	PDBs        []string           `json:"pdbs,omitempty"`
}

type Budget struct {
	Namespace          string `json:"namespace"`
	Name               string `json:"name"`
	MatchingPods       int    `json:"matchingPods"`
	DisruptionsAllowed int64  `json:"disruptionsAllowed"`
	AllowanceKnown     bool   `json:"allowanceKnown"`
}

type Result struct {
	Node      inventory.Resource `json:"node"`
	Pods      []Pod              `json:"pods"`
	TotalPods int                `json:"totalPods"`
	Evictable int                `json:"evictable"`
	Skipped   int                `json:"skipped"`
	Unmanaged int                `json:"unmanaged"`
	Budgets   []Budget           `json:"budgets"`
	Partial   bool               `json:"partial"`
	Truncated bool               `json:"truncated"`
	Notice    string             `json:"notice"`
}

func selectorFor(pdb *unstructured.Unstructured) (labels.Selector, bool) {
	raw, found, err := unstructured.NestedMap(pdb.Object, "spec", "selector")
	if err != nil || !found || raw == nil {
		return nil, false
	}
	selector := metav1.LabelSelector{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &selector); err != nil {
		return nil, false
	}
	parsed, err := metav1.LabelSelectorAsSelector(&selector)
	return parsed, err == nil
}

func hasDaemonSetOwner(pod *unstructured.Unstructured) bool {
	for _, owner := range pod.GetOwnerReferences() {
		if owner.Kind == "DaemonSet" {
			return true
		}
	}
	return false
}

func hasEmptyDir(pod *unstructured.Unstructured) bool {
	volumes, _, _ := unstructured.NestedSlice(pod.Object, "spec", "volumes")
	for _, raw := range volumes {
		volume, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if _, found, _ := unstructured.NestedMap(volume, "emptyDir"); found {
			return true
		}
	}
	return false
}

func localStorageWarnings(pod *unstructured.Unstructured, objectsByID map[string]*unstructured.Unstructured) []string {
	warnings := []string{}
	volumes, _, _ := unstructured.NestedSlice(pod.Object, "spec", "volumes")
	for _, raw := range volumes {
		volume, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if _, found, _ := unstructured.NestedMap(volume, "hostPath"); found {
			warnings = append(warnings, "Pod uses hostPath; data on the current Node may not follow it.")
			break
		}
		claim, found, _ := unstructured.NestedMap(volume, "persistentVolumeClaim")
		if !found {
			continue
		}
		claimName, _, _ := unstructured.NestedString(claim, "claimName")
		pvc := objectsByID[cluster.ID("PersistentVolumeClaim", pod.GetNamespace(), claimName)]
		if pvc == nil {
			continue
		}
		volumeName := cluster.Text(pvc, "spec", "volumeName")
		if volumeName == "" {
			continue
		}
		pv := objectsByID[cluster.ID("PersistentVolume", "", volumeName)]
		if pv != nil {
			_, isLocal, _ := unstructured.NestedMap(pv.Object, "spec", "local")
			if isLocal {
				warnings = append(warnings, "Pod uses a local PersistentVolume; Node affinity may prevent rescheduling elsewhere.")
				break
			}
		}
	}
	return warnings
}

// Build includes active Pods assigned to nodeName and matches namespace-local
// PDB selectors against each Pod's observed labels.
func Build(objects []*unstructured.Unstructured, nodeName string, synced map[string]bool) (Result, bool) {
	result := Result{Pods: []Pod{}, Budgets: []Budget{}, Partial: !synced["Pod"] || !synced["PodDisruptionBudget"] || !synced["Node"] || !synced["PersistentVolumeClaim"] || !synced["PersistentVolume"]}
	result.Notice = "Read-only estimate from cached Pod and PDB status. It does not call the eviction API; PDB allowances can change during a drain, and Kubernetes admission remains authoritative."
	var node *unstructured.Unstructured
	pods := []*unstructured.Unstructured{}
	budgets := []*unstructured.Unstructured{}
	objectsByID := map[string]*unstructured.Unstructured{}
	for _, object := range objects {
		objectsByID[cluster.ID(object.GetKind(), object.GetNamespace(), object.GetName())] = object
		switch object.GetKind() {
		case "Node":
			if object.GetName() == nodeName {
				node = object
			}
		case "Pod":
			if object.GetDeletionTimestamp() == nil && cluster.Text(object, "spec", "nodeName") == nodeName {
				phase := cluster.Text(object, "status", "phase")
				if phase != "Succeeded" && phase != "Failed" {
					pods = append(pods, object)
				}
			}
		case "PodDisruptionBudget":
			if object.GetDeletionTimestamp() == nil {
				budgets = append(budgets, object)
			}
		}
	}
	if node == nil {
		return result, false
	}
	result.Node = cluster.Summary(node)
	sort.Slice(pods, func(i, j int) bool {
		return cluster.ID("Pod", pods[i].GetNamespace(), pods[i].GetName()) < cluster.ID("Pod", pods[j].GetNamespace(), pods[j].GetName())
	})
	matchingByPDB := map[string]int{}
	selectors := map[string]labels.Selector{}
	for _, pdb := range budgets {
		if selector, ok := selectorFor(pdb); ok {
			selectors[cluster.ID("PodDisruptionBudget", pdb.GetNamespace(), pdb.GetName())] = selector
		}
	}
	for _, pod := range pods {
		preview := Pod{Resource: cluster.Summary(pod), Disposition: "eviction candidate"}
		switch {
		case pod.GetAnnotations()["kubernetes.io/config.mirror"] != "":
			preview.Disposition = "mirror Pod (cannot be deleted through the API)"
			result.Skipped++
		case hasDaemonSetOwner(pod):
			preview.Disposition = "DaemonSet Pod (requires --ignore-daemonsets; Pod remains)"
			result.Skipped++
		case len(pod.GetOwnerReferences()) == 0:
			preview.Disposition = "unmanaged Pod (drain may require force)"
			preview.Warnings = append(preview.Warnings, "No controller owner reference was observed.")
			result.Unmanaged++
		default:
			result.Evictable++
		}
		if hasEmptyDir(pod) {
			preview.Warnings = append(preview.Warnings, "Pod uses emptyDir; its local data is lost when the Pod is removed.")
		}
		preview.Warnings = append(preview.Warnings, localStorageWarnings(pod, objectsByID)...)
		if pod.GetNamespace() == "kube-system" {
			preview.Warnings = append(preview.Warnings, "Pod is in kube-system; verify the impact on cluster services before draining.")
		}
		for _, pdb := range budgets {
			selector, ok := selectors[cluster.ID("PodDisruptionBudget", pdb.GetNamespace(), pdb.GetName())]
			if !ok || pdb.GetNamespace() != pod.GetNamespace() || !selector.Matches(labels.Set(pod.GetLabels())) {
				continue
			}
			id := cluster.ID("PodDisruptionBudget", pdb.GetNamespace(), pdb.GetName())
			preview.PDBs = append(preview.PDBs, pdb.GetName())
			// A PDB governs every matching Pod, not only the ones this preview
			// considers evictable (DaemonSet, mirror and unmanaged Pods still
			// count toward the disruption budget).
			matchingByPDB[id]++
		}
		result.TotalPods++
		if len(result.Pods) < maxPreviewPods {
			result.Pods = append(result.Pods, preview)
		} else {
			result.Truncated = true
		}
	}
	for _, pdb := range budgets {
		id := cluster.ID("PodDisruptionBudget", pdb.GetNamespace(), pdb.GetName())
		matching := matchingByPDB[id]
		if matching == 0 {
			continue
		}
		allowed, found, _ := unstructured.NestedInt64(pdb.Object, "status", "disruptionsAllowed")
		result.Budgets = append(result.Budgets, Budget{Namespace: pdb.GetNamespace(), Name: pdb.GetName(), MatchingPods: matching, DisruptionsAllowed: allowed, AllowanceKnown: found})
	}
	sort.Slice(result.Budgets, func(i, j int) bool {
		return cluster.ID("PodDisruptionBudget", result.Budgets[i].Namespace, result.Budgets[i].Name) < cluster.ID("PodDisruptionBudget", result.Budgets[j].Namespace, result.Budgets[j].Name)
	})
	return result, true
}
