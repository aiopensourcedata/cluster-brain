package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/metrics"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

func TestMetricsEvidencePreservesUpstreamSampleTimeAndWindow(t *testing.T) {
	r := fixture()
	sampledAt := time.Now().UTC().Add(-30 * time.Second).Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		kind := "NodeMetricsList"
		items := []any{}
		if strings.HasSuffix(req.URL.Path, "/pods") {
			kind = "PodMetricsList"
			items = append(items, map[string]any{
				"apiVersion": "metrics.k8s.io/v1beta1", "kind": "PodMetrics",
				"metadata":  map[string]any{"name": "app", "namespace": "team"},
				"timestamp": sampledAt.Format(time.RFC3339Nano), "window": "30s",
				"containers": []any{map[string]any{"name": "app", "usage": map[string]string{"cpu": "10m", "memory": "1Mi"}}},
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"apiVersion": "metrics.k8s.io/v1beta1", "kind": kind, "items": items})
	}))
	defer server.Close()
	client, err := dynamic.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	r.Metrics = metrics.New(client, r.Store)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.Metrics.Run(ctx) }()
	defer func() { cancel(); <-done }()
	target := Target{Kind: "Pod", Namespace: "team", Name: "app"}
	timeout := time.After(2 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		e, err := r.Execute(ctx, policy.Operator(), "metrics", target, false)
		if err != nil {
			t.Fatal(err)
		}
		if e.Observation != nil {
			if !e.Observation.ObservedAt.Equal(sampledAt) || e.Observation.WindowSeconds != 30 || e.Observation.Basis != "metrics-sample" || e.Source != "metrics-cache" || !e.CollectedAt.After(e.Observation.ObservedAt) {
				t.Fatal(e)
			}
			break
		}
		select {
		case <-timeout:
			t.Fatal("metrics did not become available")
		case <-ticker.C:
		}
	}
	status, err := r.Execute(ctx, policy.Operator(), "resource_status", target, false)
	if err != nil || status.Observation != nil {
		t.Fatal("invented source observation time for informer read", status, err)
	}
	r.Metrics = nil
	missing, err := r.Execute(ctx, policy.Operator(), "metrics", target, false)
	if err != nil || missing.Observation != nil {
		t.Fatal("invented sample for disabled metrics", missing, err)
	}
}
