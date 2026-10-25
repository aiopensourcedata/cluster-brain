package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/topology"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const MaxScopeResources = 8
const MaxScopeDepth = 3

var ErrScopeChanged = errors.New("related resources changed; refresh the scope preview and approve it again")

type Scope struct {
	Root          Target               `json:"root"`
	Resources     []inventory.Resource `json:"resources"`
	Relationships []topology.Edge      `json:"relationships"`
	Version       string               `json:"version"`
	Truncated     bool                 `json:"truncated"`
	Partial       bool                 `json:"partial"`
	Notice        string               `json:"notice"`
	UIDs          map[string]string    `json:"-"`
}

func resourceTarget(r inventory.Resource) Target {
	return Target{Kind: r.Kind, Namespace: r.Namespace, Name: r.Name}
}
func (r *Registry) Scope(p policy.Principal, root Target, related bool) (Scope, error) {
	if _, err := r.Find(p, root); err != nil {
		return Scope{}, err
	}
	scope := Scope{Root: root, Resources: []inventory.Resource{}, Relationships: []topology.Edge{}, UIDs: map[string]string{}, Notice: "Scope is fixed by the platform, at most eight resources within three confirmed relationship hops in the selected namespace. Namespace hubs, selector inference and Secret/ConfigMap references never expand scope. Evidence may be incomplete or stale; relationships do not prove traffic. Logs require separate consent."}
	ready, _, warnings := r.Store.SyncStatus()
	scope.Partial = !ready || len(warnings) > 0
	byID := map[string]*unstructured.Unstructured{}
	objects := []*unstructured.Unstructured{}
	for _, u := range r.Store.Objects() {
		id := cluster.ID(u.GetKind(), u.GetNamespace(), u.GetName())
		if id == root.ID() {
			byID[id] = u
			continue
		}
		if !related || root.Namespace == "" || u.GetNamespace() != root.Namespace {
			continue
		}
		switch u.GetKind() {
		case "Deployment", "ReplicaSet", "Pod", "StatefulSet", "DaemonSet", "Service", "Ingress", "Job", "CronJob", "EndpointSlice":
			if len(objects) < 4999 {
				objects = append(objects, u)
				byID[id] = u
			} else {
				scope.Truncated = true
			}
		}
	}
	rootObject := byID[root.ID()]
	if rootObject == nil {
		return Scope{}, ErrNotFound
	}
	objects = append([]*unstructured.Unstructured{rootObject}, objects...)
	graph := topology.Confirmed(objects)
	scope.Truncated = scope.Truncated || graph.Truncated
	adjacency := map[string][]string{}
	for _, e := range graph.Edges {
		if e.Confidence != "confirmed" || byID[e.Source] == nil || byID[e.Target] == nil {
			continue
		}
		adjacency[e.Source] = append(adjacency[e.Source], e.Target)
		adjacency[e.Target] = append(adjacency[e.Target], e.Source)
	}
	for id := range adjacency {
		sort.Strings(adjacency[id])
	}
	selected := map[string]bool{root.ID(): true}
	type visit struct {
		id    string
		depth int
	}
	queue := []visit{{root.ID(), 0}}
	for i := 0; i < len(queue); i++ {
		current := queue[i]
		u := byID[current.id]
		target := resourceTarget(cluster.Summary(u))
		// Authorization is checked for every candidate, independently of topology.
		if _, err := r.Find(p, target); err != nil {
			return Scope{}, err
		}
		summary := cluster.Summary(u)
		// Scope previews identify resources; details are fetched separately.
		// Large container lists must not overflow a single SSE scope event.
		summary.Containers = []inventory.Container{}
		summary.Conditions = []inventory.Condition{}
		summary.Revision = ""
		scope.Resources = append(scope.Resources, summary)
		scope.UIDs[current.id] = string(u.GetUID())
		for _, next := range adjacency[current.id] {
			if selected[next] {
				continue
			}
			if current.depth >= MaxScopeDepth || len(queue) >= MaxScopeResources {
				scope.Truncated = true
				continue
			}
			selected[next] = true
			queue = append(queue, visit{next, current.depth + 1})
		}
	}
	for _, e := range graph.Edges {
		if selected[e.Source] && selected[e.Target] {
			if len(scope.Relationships) < 50 {
				scope.Relationships = append(scope.Relationships, e)
			} else {
				scope.Truncated = true
			}
		}
	}
	// Fingerprint identities and relationships, not fast-changing status versions.
	// Recreated objects and graph changes require new consent; routine status updates do not.
	fingerprint := struct {
		Root  Target
		UIDs  map[string]string
		Edges []topology.Edge
	}{root, scope.UIDs, scope.Relationships}
	raw, _ := json.Marshal(fingerprint)
	digest := sha256.Sum256(raw)
	scope.Version = hex.EncodeToString(digest[:])
	return scope, nil
}

func (s Scope) Public(known ...string) (json.RawMessage, error) { return encodeData(s, known...) }

func (r *Registry) ExecuteInScope(ctx context.Context, p policy.Principal, name string, t Target, scope Scope, logs bool, known ...string) (Evidence, error) {
	if err := ctx.Err(); err != nil {
		return Evidence{}, err
	}
	uid, approved := scope.UIDs[t.ID()]
	if !approved {
		return Evidence{}, ErrForbidden
	}
	u, err := r.Find(p, t)
	if err != nil {
		return Evidence{}, err
	}
	if string(u.GetUID()) != uid {
		return Evidence{}, ErrScopeChanged
	}
	if name == "related_resources" {
		if err := ctx.Err(); err != nil {
			return Evidence{}, err
		}
		resources := []map[string]string{}
		for _, resource := range scope.Resources {
			resources = append(resources, map[string]string{"id": resource.ID, "kind": resource.Kind, "status": resource.Status})
		}
		data, err := encodeData(map[string]interface{}{"resources": resources, "relationships": scope.Relationships, "truncated": scope.Truncated, "partial": scope.Partial}, known...)
		return Evidence{Tool: name, Target: t, Version: u.GetResourceVersion(), UID: string(u.GetUID()), Source: "reviewed-scope", CollectedAt: time.Now().UTC(), Data: data, Notice: scope.Notice}, err
	}
	e, err := r.execute(ctx, p, name, t, logs, u, scope.UIDs, known...)
	if err != nil {
		return e, err
	}
	if name == "resource_status" {
		resource := cluster.Summary(u)
		if len(resource.Conditions) > 4 {
			resource.Conditions = resource.Conditions[:4]
		}
		e.Data, err = encodeData(map[string]interface{}{"resource": map[string]interface{}{"id": resource.ID, "kind": resource.Kind, "namespace": resource.Namespace, "name": resource.Name, "status": resource.Status, "version": resource.Version, "conditions": resource.Conditions}}, known...)
	}
	return e, err
}
