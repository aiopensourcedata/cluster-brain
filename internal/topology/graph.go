package topology

import (
	"fmt"
	"sort"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

type Edge struct {
	Source     string `json:"source"`
	Target     string `json:"target"`
	Evidence   string `json:"evidence"`
	Confidence string `json:"confidence"`
}
type Graph struct {
	Nodes     []inventory.Resource `json:"nodes"`
	Edges     []Edge               `json:"edges"`
	Truncated bool                 `json:"truncated"`
	Partial   bool                 `json:"partial"`
	Notice    string               `json:"notice"`
}

// WithSyncStatus marks a graph as incomplete when the inventory has not
// synchronized or a watch warning is recorded. Missing edges may be temporary.
func (g Graph) WithSyncStatus(ready bool, warnings map[string]string) Graph {
	g.Partial = !ready || len(warnings) > 0
	if g.Partial {
		g.Notice += " Inventory synchronization is incomplete or has a recorded watch warning; missing relationships may be temporary."
	}
	return g
}

// Build derives relationships only within the supplied authorized snapshot.
func Build(objects []*unstructured.Unstructured) Graph { return build(objects, 500, 2000, false) }

// Confirmed excludes selector inference and unverified configuration references.
// It is used only on an already scoped snapshot, never as an authorization gate.
func Confirmed(objects []*unstructured.Unstructured) Graph { return build(objects, 5000, 10000, true) }

func build(objects []*unstructured.Unstructured, nodeLimit, edgeLimit int, confirmedOnly bool) Graph {
	g := Graph{Nodes: []inventory.Resource{}, Edges: []Edge{}, Notice: fmt.Sprintf("Kubernetes relationships do not prove application traffic. NetworkPolicy edges show matching in-cluster Pod allow rules; IPBlock peers and effective reachability are not computed. Other policies and CNI enforcement can change traffic, so no edge does not mean traffic is denied. Reference targets may be absent. Selector matches are inferred. Graph limited to %d nodes and %d edges.", nodeLimit, edgeLimit)}
	uids := map[string]*unstructured.Unstructured{}
	objectsByID := map[string]*unstructured.Unstructured{}
	nodes := map[string]bool{}
	edges := map[string]bool{}
	addNode := func(r inventory.Resource) bool {
		if nodes[r.ID] {
			return true
		}
		if len(g.Nodes) >= nodeLimit {
			g.Truncated = true
			return false
		}
		nodes[r.ID] = true
		g.Nodes = append(g.Nodes, r)
		return true
	}
	var podsByNamespace map[string][]*unstructured.Unstructured
	var podLabels map[*unstructured.Unstructured]labels.Set
	indexPods := func() {
		if podsByNamespace != nil {
			return
		}
		podsByNamespace = map[string][]*unstructured.Unstructured{}
		podLabels = map[*unstructured.Unstructured]labels.Set{}
		for _, u := range objects {
			if u.GetKind() == "Pod" {
				podsByNamespace[u.GetNamespace()] = append(podsByNamespace[u.GetNamespace()], u)
				podLabels[u] = labels.Set(u.GetLabels())
			}
		}
	}
	for _, u := range objects {
		if u.GetKind() == "Event" {
			continue
		}
		if u.GetUID() != "" {
			uids[string(u.GetUID())] = u
		}
		objectsByID[cluster.ID(u.GetKind(), u.GetNamespace(), u.GetName())] = u
		addNode(cluster.Summary(u))
	}
	add := func(a, b, e, c string) {
		key := a + "|" + b + "|" + e
		if !nodes[a] || !nodes[b] || edges[key] {
			return
		}
		if len(g.Edges) >= edgeLimit {
			g.Truncated = true
			return
		}
		edges[key] = true
		g.Edges = append(g.Edges, Edge{a, b, e, c})
	}
	for _, u := range objects {
		kind, ns := u.GetKind(), u.GetNamespace()
		id := cluster.ID(kind, ns, u.GetName())
		if !nodes[id] {
			continue
		}
		if ns != "" {
			add(cluster.ID("Namespace", "", ns), id, "metadata.namespace", "confirmed")
		}
		for _, ref := range u.GetOwnerReferences() {
			if owner := uids[string(ref.UID)]; owner != nil && owner.GetKind() == ref.Kind && owner.GetName() == ref.Name && (owner.GetNamespace() == ns || owner.GetNamespace() == "") {
				add(cluster.ID(owner.GetKind(), owner.GetNamespace(), owner.GetName()), id, "metadata.ownerReferences.uid", "confirmed")
			}
		}
		if kind == "Service" && !confirmedOnly {
			selector, _, _ := unstructured.NestedStringMap(u.Object, "spec", "selector")
			if len(selector) > 0 {
				// Build the selector and label sets once per Service/Pod rather
				// than once per Service-Pod pair.
				indexPods()
				matcher := labels.SelectorFromSet(selector)
				for _, p := range podsByNamespace[ns] {
					if matcher.Matches(podLabels[p]) {
						add(id, cluster.ID("Pod", ns, p.GetName()), "spec.selector matches metadata.labels", "inferred")
					}
				}
			}
		}
		if kind == "EndpointSlice" {
			svc := cluster.ID("Service", ns, u.GetLabels()["kubernetes.io/service-name"])
			if confirmedOnly {
				staleOwner := false
				for _, owner := range u.GetOwnerReferences() {
					if owner.Kind == "Service" {
						service := objectsByID[svc]
						if service == nil || string(owner.UID) != string(service.GetUID()) || owner.Name != service.GetName() {
							staleOwner = true
						}
					}
				}
				if staleOwner {
					continue
				}
			}
			endpoints, _, _ := unstructured.NestedSlice(u.Object, "endpoints")
			for _, v := range endpoints {
				ep, _ := v.(map[string]interface{})
				target, _ := ep["targetRef"].(map[string]interface{})
				uid, _ := target["uid"].(string)
				p := uids[uid]
				name, _ := target["name"].(string)
				refKind, _ := target["kind"].(string)
				refNS, _ := target["namespace"].(string)
				if p != nil && p.GetKind() == "Pod" && p.GetNamespace() == ns && p.GetName() == name && refKind == "Pod" && (refNS == "" || refNS == ns) {
					add(svc, cluster.ID("Pod", ns, p.GetName()), "EndpointSlice targetRef.uid: "+u.GetName(), "confirmed")
				}
			}
		}
		if kind == "Ingress" {
			walk(u.Object["spec"], func(k string, m map[string]interface{}) {
				if k == "service" {
					if name, ok := m["name"].(string); ok {
						add(id, cluster.ID("Service", ns, name), "Ingress backend.service", "confirmed")
					}
				}
			})
		}
		if kind == "PersistentVolumeClaim" {
			volumeName := cluster.Text(u, "spec", "volumeName")
			if volumeName != "" {
				pvID := cluster.ID("PersistentVolume", "", volumeName)
				pv := objectsByID[pvID]
				if pv != nil {
					claimNS := cluster.Text(pv, "spec", "claimRef", "namespace")
					claimName := cluster.Text(pv, "spec", "claimRef", "name")
					claimUID := cluster.Text(pv, "spec", "claimRef", "uid")
					if cluster.Text(u, "status", "phase") == "Bound" && claimNS == ns && claimName == u.GetName() && (claimUID == "" || claimUID == string(u.GetUID())) {
						add(id, pvID, "PVC status Bound + spec.volumeName + PV claimRef", "confirmed")
					}
				}
			}
			if className := cluster.Text(u, "spec", "storageClassName"); className != "" {
				classID := cluster.ID("StorageClass", "", className)
				if objectsByID[classID] != nil {
					add(id, classID, "spec.storageClassName", "confirmed")
				}
			}
		}
		if kind == "PersistentVolume" {
			claimNS := cluster.Text(u, "spec", "claimRef", "namespace")
			claimName := cluster.Text(u, "spec", "claimRef", "name")
			claimUID := cluster.Text(u, "spec", "claimRef", "uid")
			claimID := cluster.ID("PersistentVolumeClaim", claimNS, claimName)
			claim := objectsByID[claimID]
			if claim != nil && cluster.Text(claim, "status", "phase") == "Bound" && cluster.Text(claim, "spec", "volumeName") == u.GetName() && (claimUID == "" || claimUID == string(claim.GetUID())) {
				add(claimID, id, "PVC status Bound + spec.volumeName + PV claimRef", "confirmed")
			}
			if className := cluster.Text(u, "spec", "storageClassName"); className != "" {
				classID := cluster.ID("StorageClass", "", className)
				if objectsByID[classID] != nil {
					add(id, classID, "spec.storageClassName", "confirmed")
				}
			}
		}
		if kind == "VolumeAttachment" {
			pvName := cluster.Text(u, "spec", "source", "persistentVolumeName")
			pvID := cluster.ID("PersistentVolume", "", pvName)
			if pvName != "" && objectsByID[pvID] != nil {
				add(pvID, id, "spec.source.persistentVolumeName", "confirmed")
			}
			nodeName := cluster.Text(u, "spec", "nodeName")
			nodeID := cluster.ID("Node", "", nodeName)
			if nodeName != "" && objectsByID[nodeID] != nil {
				add(id, nodeID, "spec.nodeName", "confirmed")
			}
		}
		if kind == "Pod" {
			volumes, _, _ := unstructured.NestedSlice(u.Object, "spec", "volumes")
			for _, raw := range volumes {
				volume, ok := raw.(map[string]interface{})
				if !ok {
					continue
				}
				claim, _ := volume["persistentVolumeClaim"].(map[string]interface{})
				claimName, _ := claim["claimName"].(string)
				claimID := cluster.ID("PersistentVolumeClaim", ns, claimName)
				if claimName != "" && objectsByID[claimID] != nil {
					add(id, claimID, "spec.volumes.persistentVolumeClaim.claimName", "confirmed")
				}
			}
		}
		if !confirmedOnly && (kind == "Pod" || kind == "Deployment" || kind == "StatefulSet" || kind == "DaemonSet" || kind == "ReplicaSet" || kind == "Job" || kind == "CronJob") {
			walk(u.Object["spec"], func(k string, m map[string]interface{}) {
				refKind, field := "", "name"
				switch k {
				case "secretKeyRef", "secretRef", "imagePullSecrets":
					refKind = "Secret"
				case "secret":
					refKind = "Secret"
					field = "secretName"
				case "configMapKeyRef", "configMapRef", "configMap":
					refKind = "ConfigMap"
				}
				if k == "secret" {
					if _, ok := m[field]; !ok {
						field = "name"
					}
				}
				if name, ok := m[field].(string); ok && name != "" && refKind != "" {
					target := cluster.ID(refKind, ns, name)
					addNode(inventory.Resource{ID: target, Kind: refKind, Namespace: ns, Name: name, Status: "Reference only", Conditions: []inventory.Condition{}, Containers: []inventory.Container{}})
					add(id, target, "spec reference (existence unverified)", "confirmed")
				}
			})
		}
	}
	if !confirmedOnly {
		policyEdges, truncated := networkPolicyEdges(objects, nodes)
		for _, edge := range policyEdges {
			add(edge.Source, edge.Target, edge.Evidence, edge.Confidence)
		}
		g.Truncated = g.Truncated || truncated
	}
	sort.Slice(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	sort.Slice(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		return a.Source+a.Target+a.Evidence < b.Source+b.Target+b.Evidence
	})
	return g
}
func walk(v interface{}, visit func(string, map[string]interface{})) {
	switch x := v.(type) {
	case map[string]interface{}:
		for k, v := range x {
			if m, ok := v.(map[string]interface{}); ok {
				visit(k, m)
			}
			if items, ok := v.([]interface{}); ok {
				for _, item := range items {
					if m, ok := item.(map[string]interface{}); ok {
						visit(k, m)
					}
				}
			}
			walk(v, visit)
		}
	case []interface{}:
		for _, v := range x {
			walk(v, visit)
		}
	}
}
