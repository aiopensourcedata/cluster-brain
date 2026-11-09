// Package metrics caches optional, current Kubernetes Metrics API samples.
package metrics

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

const Interval = 30 * time.Second
const MaxAge = 2 * time.Minute
const maxSamples = 5000

type Resources struct {
	CPUMilliCores *float64 `json:"cpuMilliCores"`
	MemoryBytes   *int64   `json:"memoryBytes"`
}
type Container struct {
	Name     string    `json:"name"`
	Usage    Resources `json:"usage"`
	Requests Resources `json:"requests"`
	Limits   Resources `json:"limits"`
}
type Sample struct {
	ID            string      `json:"id"`
	Kind          string      `json:"kind"`
	Namespace     string      `json:"namespace"`
	Name          string      `json:"name"`
	Timestamp     time.Time   `json:"timestamp"`
	WindowSeconds float64     `json:"windowSeconds"`
	Usage         Resources   `json:"usage"`
	Requests      *Resources  `json:"requests,omitempty"`
	Limits        *Resources  `json:"limits,omitempty"`
	Allocatable   *Resources  `json:"allocatable,omitempty"`
	Containers    []Container `json:"containers"`
	Stale         bool        `json:"stale"`
}
type Availability struct {
	Status      string     `json:"status"`
	Reason      string     `json:"reason,omitempty"`
	CollectedAt *time.Time `json:"collectedAt,omitempty"`
	Truncated   bool       `json:"truncated"`
}
type Result struct {
	Status string                  `json:"status"`
	Reason string                  `json:"reason"`
	Items  []Sample                `json:"items"`
	Total  int                     `json:"total"`
	Kinds  map[string]Availability `json:"kinds"`
	Notice string                  `json:"notice"`
}
type dataset struct {
	items        []Sample
	availability Availability
}
type Service struct {
	mu     sync.RWMutex
	client dynamic.Interface
	store  *cluster.Store
	data   map[string]dataset
}

func New(client dynamic.Interface, store *cluster.Store) *Service {
	return &Service{client: client, store: store, data: map[string]dataset{}}
}

// Run refreshes metrics independently of request traffic and inventory readiness.
func (s *Service) Run(ctx context.Context) {
	s.refresh(ctx)
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refresh(ctx)
		}
	}
}
func (s *Service) refresh(ctx context.Context) {
	for _, kind := range []string{"Node", "Pod"} {
		if ctx.Err() != nil {
			return
		}
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		items, truncated, invalid, err := s.collect(bounded, kind)
		cancel()
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		if err != nil {
			// Do not serve old data after permission loss or an upstream failure.
			s.data[kind] = dataset{availability: Availability{Status: "unavailable", Reason: failureReason(err)}}
		} else if len(items) == 0 && invalid > 0 {
			s.data[kind] = dataset{availability: Availability{Status: "unavailable", Reason: "Metrics API returned only invalid samples", Truncated: true}}
		} else {
			at := time.Now().UTC()
			reason := ""
			if invalid > 0 {
				reason = "Some metrics samples were invalid and omitted"
			}
			s.data[kind] = dataset{items: items, availability: Availability{Status: "available", Reason: reason, CollectedAt: &at, Truncated: truncated || invalid > 0}}
		}
		s.mu.Unlock()
	}
}
func failureReason(err error) string {
	switch {
	case apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return "Metrics API access denied; check optional metrics RBAC"
	case apierrors.IsNotFound(err):
		return "Kubernetes Metrics API is not installed or does not serve metrics.k8s.io/v1beta1"
	case errors.Is(err, context.DeadlineExceeded):
		return "Kubernetes Metrics API request timed out"
	default:
		return "Kubernetes Metrics API is unavailable or returned invalid samples"
	}
}
func (s *Service) collect(ctx context.Context, kind string) ([]Sample, bool, int, error) {
	resource := "pods"
	if kind == "Node" {
		resource = "nodes"
	}
	client := s.client.Resource(schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: resource})
	out := []Sample{}
	invalid := 0
	token := ""
	// API servers may ignore limit, so enforce a local count as well.
	for pages := 0; pages < 10; pages++ {
		list, err := client.List(ctx, metav1.ListOptions{Limit: 500, Continue: token})
		if err != nil {
			return nil, false, 0, err
		}
		for i := range list.Items {
			if len(out) >= maxSamples {
				return out, true, invalid, nil
			}
			sample, err := decode(&list.Items[i], kind)
			if err != nil {
				// One malformed object must not hide every valid sample.
				invalid++
				continue
			}
			out = append(out, sample)
		}
		token = list.GetContinue()
		if token == "" {
			return out, false, invalid, nil
		}
	}
	return out, true, invalid, nil
}
func Disabled() Result {
	return Result{Status: "disabled", Reason: "Enable features.metrics / CB_METRICS_ENABLED and install a compatible Kubernetes Metrics API", Items: []Sample{}, Kinds: map[string]Availability{}, Notice: "No metrics are fabricated. Metrics are optional; inventory remains available."}
}

func (s *Service) Snapshot(kind, namespace, name string, limit, offset int) Result {
	if s == nil {
		return Disabled()
	}
	now := time.Now().UTC()
	s.mu.RLock()
	copied := make(map[string]dataset, len(s.data))
	for k, d := range s.data {
		copied[k] = d
	}
	s.mu.RUnlock()
	inventory := map[string]*unstructured.Unstructured{}
	for _, u := range s.store.Objects() {
		if u.GetKind() == "Pod" || u.GetKind() == "Node" {
			inventory[cluster.ID(u.GetKind(), u.GetNamespace(), u.GetName())] = u
		}
	}
	result := Result{Status: "unavailable", Reason: "Waiting for current metrics samples", Items: []Sample{}, Kinds: map[string]Availability{}, Notice: "CPU is average usage over the sample window; memory is working set. Samples older than two minutes are stale. Requests/limits are configuration, not utilization or throttling evidence. No historical charts are stored."}
	selected := []Sample{}
	successful, unavailable, stale, incomplete := 0, 0, false, false
	for _, k := range []string{"Node", "Pod"} {
		if kind != "" && kind != k || namespace != "" && k == "Node" {
			continue
		}
		d, ok := copied[k]
		if !ok {
			d.availability = Availability{Status: "unavailable", Reason: "Waiting for first metrics sample"}
		}
		a := d.availability
		if a.Truncated {
			incomplete = true
		}
		if a.Status == "available" {
			successful++
			if a.CollectedAt == nil || now.Sub(*a.CollectedAt) > MaxAge {
				a.Status = "stale"
				a.Reason = "Metrics collector has not refreshed within two minutes"
				stale = true
			}
		} else {
			unavailable++
		}
		for _, original := range d.items {
			if namespace != "" && original.Namespace != namespace || name != "" && original.Name != name {
				continue
			}
			// Join only to resources still present in inventory; missing/replaced objects
			// must not gain invented usage or configuration values.
			u := inventory[original.ID]
			if u == nil {
				continue
			}
			if created := u.GetCreationTimestamp(); !created.IsZero() && original.Timestamp.Before(created.Time) {
				continue
			}
			sample := original
			sample.Containers = append([]Container{}, original.Containers...)
			sample.Stale = a.Status == "stale" || now.Sub(sample.Timestamp) > MaxAge || sample.Timestamp.After(now.Add(time.Minute))
			stale = stale || sample.Stale
			enrich(&sample, u)
			selected = append(selected, sample)
		}
		result.Kinds[k] = a
	}
	if successful > 0 {
		result.Status = "available"
		result.Reason = "Current resource metrics"
		if unavailable > 0 || incomplete {
			result.Status = "partial"
			result.Reason = "Some resource metrics are unavailable or incomplete"
		}
		if stale {
			result.Status = "stale"
			result.Reason = "Some metrics samples are stale; inspect sample timestamps"
		}
		if len(selected) == 0 {
			result.Status = "unavailable"
			result.Reason = "No metrics samples match the current inventory and filters"
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].ID < selected[j].ID })
	result.Total = len(selected)
	offset = min(offset, result.Total)
	result.Items = selected[offset:min(offset+limit, result.Total)]
	return result
}
