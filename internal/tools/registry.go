// Package tools owns the constrained investigation surface. No arbitrary API paths or shell.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"github.com/aiopensourcedata/cluster-brain/internal/metrics"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/topology"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"
)

var ErrForbidden = errors.New("investigation access denied")
var ErrNotFound = errors.New("target is not in the inventory")
var Names = []string{"resource_status", "health_findings", "related_resources", "events", "rollout", "logs", "metrics", "recent_changes"}

type Target struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

func (t Target) ID() string { return cluster.ID(t.Kind, t.Namespace, t.Name) }
func (t Target) Validate() error {
	if len(validation.IsDNS1123Subdomain(t.Name)) > 0 {
		return errors.New("invalid resource name")
	}
	clusterScoped := t.Kind == "Node" || t.Kind == "Namespace"
	if !clusterScoped && len(validation.IsDNS1123Label(t.Namespace)) > 0 {
		return errors.New("namespace is required")
	}
	if clusterScoped && t.Namespace != "" {
		return errors.New("cluster-scoped target must have an empty namespace")
	}
	for _, d := range cluster.Definitions {
		if d.Kind == t.Kind && t.Kind != "Event" {
			return nil
		}
	}
	return errors.New("unsupported target kind")
}

type Evidence struct {
	ID          string           `json:"id"`
	Tool        string           `json:"tool"`
	Target      Target           `json:"target"`
	CollectedAt time.Time        `json:"collectedAt"`
	Version     string           `json:"version"`
	UID         string           `json:"uid,omitempty"`
	Source      string           `json:"source,omitempty"`
	Observation *ObservationTime `json:"observation,omitempty"`
	Data        json.RawMessage  `json:"data"`
	Notice      string           `json:"notice,omitempty"`
}

// ObservationTime describes an upstream sample, never the time an informer
// object was read. A missing value means source observation time is unknown.
type ObservationTime struct {
	ObservedAt    time.Time `json:"observedAt"`
	WindowSeconds float64   `json:"windowSeconds,omitempty"`
	Basis         string    `json:"basis"`
}
type Registry struct {
	Store         *cluster.Store
	Logs          cluster.LogReader
	LogsEnabled   bool
	Metrics       *metrics.Service
	SnapshotKinds map[string]bool
}

// syncStatus reports informer synchronization for live inventory. A bounded
// one-shot observer can instead provide the kinds it fully fetched, keeping
// snapshot coverage distinct from informer lifecycle state.
func (r *Registry) syncStatus() (bool, map[string]bool, map[string]string) {
	if r.SnapshotKinds == nil {
		return r.Store.SyncStatus()
	}
	states := make(map[string]bool, len(r.SnapshotKinds))
	ready := len(r.SnapshotKinds) > 0
	for kind, complete := range r.SnapshotKinds {
		states[kind] = complete
		ready = ready && complete
	}
	return ready, states, map[string]string{}
}

func (r *Registry) Find(p policy.Principal, t Target) (*unstructured.Unstructured, error) {
	if !p.Read || p.Actor == "" {
		return nil, ErrForbidden
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	if u, ok := r.Store.Get(t.Kind, t.Namespace, t.Name); ok {
		return u, nil
	}
	return nil, ErrNotFound
}
func (r *Registry) ReadLogs(ctx context.Context, p policy.Principal, t Target, container string, lines int, previous bool) (cluster.LogResult, error) {
	if !r.LogsEnabled || r.Logs == nil {
		return cluster.LogResult{}, errors.New("Pod log access is disabled")
	}
	u, err := r.Find(p, t)
	if err != nil {
		return cluster.LogResult{}, err
	}
	if t.Kind != "Pod" {
		return cluster.LogResult{}, errors.New("logs require a Pod target")
	}
	if lines < 1 || lines > 500 {
		return cluster.LogResult{}, errors.New("lines must be 1–500")
	}
	found := false
	for _, field := range []string{"containers", "initContainers", "ephemeralContainers"} {
		cs, _, _ := unstructured.NestedSlice(u.Object, "spec", field)
		for _, v := range cs {
			m, _ := v.(map[string]interface{})
			found = found || m["name"] == container
		}
	}
	if !found || container == "" {
		return cluster.LogResult{}, errors.New("a declared container name is required")
	}
	result, err := r.Logs.Read(ctx, cluster.LogRequest{Namespace: t.Namespace, Name: t.Name, Container: container, Lines: lines, Previous: previous})
	result.Text = sanitize.Bound(sanitize.Text(result.Text), cluster.MaxLogBytes)
	return result, err
}
func (r *Registry) Execute(ctx context.Context, p policy.Principal, name string, t Target, shareLogs bool, known ...string) (Evidence, error) {
	if err := ctx.Err(); err != nil {
		return Evidence{}, err
	}
	u, err := r.Find(p, t)
	if err != nil {
		return Evidence{}, err
	}
	return r.execute(ctx, p, name, t, shareLogs, u, nil, known...)
}

// ExecuteForUID pins a single-resource investigation to the object it started
// with. It never follows a name to a replacement object, even without related
// scope expansion. Authorization still runs independently of the expected UID.
func (r *Registry) ExecuteForUID(ctx context.Context, p policy.Principal, name string, t Target, uid string, shareLogs bool, known ...string) (Evidence, error) {
	if err := ctx.Err(); err != nil {
		return Evidence{}, err
	}
	u, err := r.Find(p, t)
	if err != nil {
		return Evidence{}, err
	}
	if uid == "" || string(u.GetUID()) != uid {
		return Evidence{}, ErrScopeChanged
	}
	return r.execute(ctx, p, name, t, shareLogs, u, nil, known...)
}
func (r *Registry) execute(ctx context.Context, p policy.Principal, name string, t Target, shareLogs bool, u *unstructured.Unstructured, approved map[string]string, known ...string) (Evidence, error) {
	var err error
	e := Evidence{Tool: name, Target: t, CollectedAt: time.Now().UTC(), Version: u.GetResourceVersion(), UID: string(u.GetUID()), Source: "kubernetes-informer-cache"}
	var data interface{}
	switch name {
	case "resource_status":
		ready, _, watchErrors := r.syncStatus()
		if r.SnapshotKinds != nil {
			data = map[string]interface{}{"resource": cluster.Summary(u), "inventory": map[string]interface{}{"sourceMode": "bounded_one_shot_snapshot", "collectionComplete": ready}}
			e.Notice = "One-shot API snapshot; completeness applies only to explicitly collected resource kinds and does not imply continuous freshness."
		} else {
			data = map[string]interface{}{"resource": cluster.Summary(u), "inventory": map[string]interface{}{"initialSyncComplete": ready, "watchErrorAt": watchErrors}}
			e.Notice = "Initial sync is not a continuous freshness guarantee. Watch-error timestamps are historical; data may be stale during disconnection."
		}
	case "health_findings":
		_, states, _ := r.syncStatus()
		items := findings.Scan(r.Store.Objects(), states, time.Now())
		selected := []findings.Finding{}
		for _, finding := range items {
			if finding.Resource.ID == t.ID() && len(selected) < 20 {
				selected = append(selected, finding)
			}
		}
		data = selected
		e.Notice = "At most 20 deterministic cached health findings for this target; observations, not root-cause diagnoses."
	case "events":
		if r.SnapshotKinds != nil {
			e.Notice = "Most recent 20 Events present in the bounded one-shot snapshot and matched by resource UID."
		} else {
			e.Notice = "Most recent 20 cached events matched by resource UID; retention and synchronization may be incomplete."
		}
		events := cluster.Events(r.Store.Objects(), t.Namespace, string(u.GetUID()))
		if len(events) > 20 {
			events = events[:20]
		}
		data = events
	case "related_resources":
		objects := []*unstructured.Unstructured{}
		for _, o := range r.Store.Objects() {
			if o.GetNamespace() == t.Namespace || o.GetKind() == "Namespace" && o.GetName() == t.Namespace {
				objects = append(objects, o)
			}
		}
		g := topology.Build(objects)
		edges := []topology.Edge{}
		nodes := []interface{}{}
		ids := map[string]bool{}
		for _, edge := range g.Edges {
			if edge.Source == t.ID() || edge.Target == t.ID() {
				if len(edges) >= 50 {
					break
				}
				edges = append(edges, edge)
				ids[edge.Source] = true
				ids[edge.Target] = true
			}
		}
		for _, node := range g.Nodes {
			if ids[node.ID] {
				nodes = append(nodes, map[string]string{"id": node.ID, "kind": node.Kind, "status": node.Status})
			}
		}
		data = map[string]interface{}{"edges": edges, "resources": nodes, "graphTruncated": g.Truncated}
		e.Notice = "At most 50 direct relationships. Selector edges are inferred; references do not prove traffic or target existence."
	case "rollout":
		if t.Kind != "Deployment" {
			data = map[string]string{"status": "not_applicable", "reason": "Retained ReplicaSet rollout evidence is supported for Deployment targets only"}
			break
		}
		sets := []interface{}{}
		for _, o := range r.Store.Objects() {
			if o.GetKind() != "ReplicaSet" || o.GetNamespace() != t.Namespace {
				continue
			}
			if approved != nil {
				uid, ok := approved[cluster.ID(o.GetKind(), o.GetNamespace(), o.GetName())]
				if !ok || uid != string(o.GetUID()) {
					continue
				}
			}
			for _, owner := range o.GetOwnerReferences() {
				if owner.UID == u.GetUID() && owner.Name == t.Name && owner.Kind == t.Kind {
					if len(sets) < 20 {
						sets = append(sets, cluster.Summary(o))
					}
				}
			}
		}
		data = map[string]interface{}{"current": cluster.Summary(u), "replicaSets": sets}
		e.Notice = "Current revision and at most 20 retained owned ReplicaSets only; no durable rollout or change history."
	case "logs":
		e.Source = "kubernetes-pod-logs"
		if !shareLogs {
			return Evidence{}, ErrForbidden
		}
		if t.Kind != "Pod" {
			data = map[string]string{"status": "unavailable", "reason": "Select a Pod to include logs"}
			break
		}
		summary := cluster.Summary(u)
		if len(summary.Containers) == 0 {
			data = map[string]string{"status": "unavailable", "reason": "No container found"}
			break
		}
		result, err := r.ReadLogs(ctx, p, t, summary.Containers[0].Name, 100, false)
		if err != nil {
			return Evidence{}, err
		}
		if len(result.Text) > 4096 {
			result.Text = sanitize.Bound(result.Text, 4093)
			result.Truncated = true
			result.Notice += " AI evidence excerpt further limited to 4 KiB."
		}
		data = result
	case "metrics":
		e.Source = "metrics-cache"
		if t.Kind != "Pod" && t.Kind != "Node" {
			data = map[string]string{"status": "not_applicable", "reason": "Current metrics are available for Pod and Node targets; inspect related Pods for workloads"}
		} else {
			snapshot := r.Metrics.Snapshot(t.Kind, t.Namespace, t.Name, 1, 0)
			data = snapshot
			if len(snapshot.Items) == 1 {
				sample := snapshot.Items[0]
				e.Observation = &ObservationTime{ObservedAt: sample.Timestamp, WindowSeconds: sample.WindowSeconds, Basis: "metrics-sample"}
			}
		}
	case "recent_changes":
		e.Source = "unavailable"
		data = map[string]string{"status": "unavailable", "reason": "Durable history is not enabled"}
	default:
		return Evidence{}, errors.New("unknown investigation tool")
	}
	// Some tools consult another cache snapshot or an upstream source. Discard
	// their result if the target was replaced while the tool was running.
	current, err := r.Find(p, t)
	if err != nil {
		return Evidence{}, err
	}
	if current.GetUID() != u.GetUID() {
		return Evidence{}, ErrScopeChanged
	}
	e.Data, err = encodeData(data, known...)
	if err != nil {
		return Evidence{}, err
	}
	if len(e.Data) > 48<<10 {
		e.Data = json.RawMessage(`{"status":"truncated","reason":"Evidence exceeded the 48 KiB per-tool bound"}`)
		e.Notice = "Narrow the target or use the resource explorer"
	}
	return e, nil
}
func encodeData(data interface{}, known ...string) (json.RawMessage, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var clean interface{}
	if err = json.Unmarshal(raw, &clean); err != nil {
		return nil, err
	}
	return json.Marshal(redact(clean, known...))
}

func redact(v interface{}, known ...string) interface{} {
	switch x := v.(type) {
	case string:
		return sanitize.Bound(sanitize.Text(x, known...), 4096)
	case []interface{}:
		for i, item := range x {
			x[i] = redact(item, known...)
		}
	case map[string]interface{}:
		for k, item := range x {
			x[k] = redact(item, known...)
		}
	}
	return v
}
func ToolNames() string { return fmt.Sprint(Names) }
