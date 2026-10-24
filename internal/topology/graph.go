package topology

import (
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
	Notice    string               `json:"notice"`
}

// Build derives relationships only within the supplied authorized snapshot.
func Build(objects []*unstructured.Unstructured) Graph {
	g := Graph{Nodes: []inventory.Resource{}, Edges: []Edge{}, Notice: "Owner and endpoint evidence describes Kubernetes relationships, not application traffic. Reference targets may be absent. Selector matches are inferred. Graph limited to 500 nodes and 2000 edges."}
	uids := map[string]*unstructured.Unstructured{}
	nodes := map[string]bool{}
	edges := map[string]bool{}
	addNode := func(r inventory.Resource) bool {
		if nodes[r.ID] {
			return true
		}
		if len(g.Nodes) >= 500 {
			g.Truncated = true
			return false
		}
		nodes[r.ID] = true
		g.Nodes = append(g.Nodes, r)
		return true
	}
	for _, u := range objects {
		if u.GetKind() == "Event" {
			continue
		}
		if u.GetUID() != "" {
			uids[string(u.GetUID())] = u
		}
		addNode(cluster.Summary(u))
	}
	add := func(a, b, e, c string) {
		key := a + "|" + b + "|" + e
		if !nodes[a] || !nodes[b] || edges[key] {
			return
		}
		if len(g.Edges) >= 2000 {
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
		if kind == "Service" {
			selector, _, _ := unstructured.NestedStringMap(u.Object, "spec", "selector")
			if len(selector) > 0 {
				for _, p := range objects {
					if p.GetKind() == "Pod" && p.GetNamespace() == ns && labels.SelectorFromSet(selector).Matches(labels.Set(p.GetLabels())) {
						add(id, cluster.ID("Pod", ns, p.GetName()), "spec.selector matches metadata.labels", "inferred")
					}
				}
			}
		}
		if kind == "EndpointSlice" {
			svc := cluster.ID("Service", ns, u.GetLabels()["kubernetes.io/service-name"])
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
		if kind == "Pod" || kind == "Deployment" || kind == "StatefulSet" || kind == "DaemonSet" || kind == "ReplicaSet" || kind == "Job" || kind == "CronJob" {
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
