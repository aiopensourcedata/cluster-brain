package metrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

func TestCollectorUsesBoundedReadOnlyMetricsAPI(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/apis/metrics.k8s.io/v1beta1/pods" || r.URL.Query().Get("limit") != "500" {
			t.Error("unexpected request", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"apiVersion": "metrics.k8s.io/v1beta1", "kind": "PodMetricsList", "metadata": map[string]interface{}{}, "items": []interface{}{sampleObject("Pod", "a", "app").Object}})
	}))
	defer server.Close()
	client, err := dynamic.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	service := New(client, cluster.New())
	samples, truncated, invalid, err := service.collect(context.Background(), "Pod")
	if err != nil || truncated || invalid != 0 || len(samples) != 1 || calls != 1 {
		t.Fatal(samples, truncated, invalid, err, calls)
	}
}
func TestCollectorCancelsActiveRequest(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-r.Context().Done() }))
	defer server.Close()
	client, err := dynamic.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	service := New(client, cluster.New())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); service.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("collector did not cancel its active request")
	}
}
