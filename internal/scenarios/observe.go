package scenarios

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

// observe receives only the reader's snapshot, not the fault plan or admin client.
// Input objects are never written to disk; exported tools sanitize public DTOs.
func observe(ctx context.Context, s state, ns string) (evidence.Bundle, error) {
	started := time.Now().UTC()
	store := cluster.New()
	add := func(kind string, object any) error {
		data, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
		if err != nil {
			return err
		}
		store.Upsert(kind, &unstructured.Unstructured{Object: data})
		return nil
	}
	if err := add("Deployment", s.deployment); err != nil {
		return evidence.Bundle{}, err
	}
	for i := range s.pods.Items {
		if err := add("Pod", &s.pods.Items[i]); err != nil {
			return evidence.Bundle{}, err
		}
	}
	for i := range s.sets.Items {
		if err := add("ReplicaSet", &s.sets.Items[i]); err != nil {
			return evidence.Bundle{}, err
		}
	}
	for i := range s.services.Items {
		if err := add("Service", &s.services.Items[i]); err != nil {
			return evidence.Bundle{}, err
		}
	}
	for i := range s.events.Items {
		if err := add("Event", &s.events.Items[i]); err != nil {
			return evidence.Bundle{}, err
		}
	}
	for i := range s.slices.Items {
		if err := add("EndpointSlice", &s.slices.Items[i]); err != nil {
			return evidence.Bundle{}, err
		}
	}
	registry := &tools.Registry{Store: store, SnapshotKinds: map[string]bool{
		"Deployment": true, "Pod": true, "ReplicaSet": true, "Service": true,
		"Event": true, "EndpointSlice": true,
	}}
	actor := policy.Principal{Actor: "scenario-observer", Read: true}
	root := tools.Target{Kind: "Deployment", Namespace: ns, Name: appName}
	scope, err := registry.Scope(actor, root, true)
	if err != nil {
		return evidence.Bundle{}, err
	}
	public, err := scope.Public()
	if err != nil {
		return evidence.Bundle{}, err
	}
	b := evidence.Bundle{SchemaVersion: evidence.SchemaVersion, Run: evidence.Run{Mode: "evidence-only", SchemaVersion: evidence.SchemaVersion, ID: rand.Text(), StartedAt: started, Target: root, IncludeRelated: true, ScopeVersion: scope.Version}, Scope: public, Evidence: []tools.Evidence{}, Warnings: []string{"Read-only namespace API snapshot; no model was invoked. Source observation freshness and complete cluster coverage are not established."}, Outcome: "complete"}
	for _, resource := range scope.Resources {
		target := tools.Target{Kind: resource.Kind, Namespace: resource.Namespace, Name: resource.Name}
		for _, name := range []string{"resource_status", "events", "health_findings"} {
			e, err := registry.ExecuteInScope(ctx, actor, name, target, scope, false)
			if err != nil {
				return evidence.Bundle{}, err
			}
			e.ID, e.Source = fmt.Sprintf("E%d", len(b.Evidence)+1), "scenario-snapshot"
			e.Notice += " Bounded namespace API snapshot, not a running informer cache."
			b.Evidence = append(b.Evidence, e)
		}
	}
	if len(b.Evidence) < 24 {
		e, err := registry.ExecuteInScope(ctx, actor, "related_resources", root, scope, false)
		if err != nil {
			return evidence.Bundle{}, err
		}
		e.ID, e.Source = fmt.Sprintf("E%d", len(b.Evidence)+1), "scenario-snapshot"
		b.Evidence = append(b.Evidence, e)
	}
	if scope.Truncated {
		b.Warnings = append(b.Warnings, "Related-resource scope was truncated.")
	}
	b.FinishedAt = time.Now().UTC()
	return b, b.Validate()
}
