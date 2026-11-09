package metrics

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
)

func sampleObject(kind, namespace, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "metrics.k8s.io/v1beta1", "kind": kind + "Metrics", "metadata": map[string]interface{}{"name": name, "namespace": namespace}, "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "window": "30s"}}
	usage := map[string]interface{}{"cpu": "123456789n", "memory": "64Mi"}
	if kind == "Node" {
		u.Object["usage"] = usage
	} else {
		u.Object["containers"] = []interface{}{map[string]interface{}{"name": "app", "usage": usage}}
	}
	return u
}
func fixture() (*Service, *fake.FakeDynamicClient) {
	store := cluster.New()
	for _, ns := range []string{"a", "b"} {
		store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": ns}, "spec": map[string]interface{}{"containers": []interface{}{map[string]interface{}{"name": "app", "resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "250m", "memory": "128Mi"}, "limits": map[string]interface{}{"cpu": "1", "memory": "256Mi"}}, "env": []interface{}{map[string]interface{}{"name": "PASSWORD", "value": "SECRET-SENTINEL"}}}}}}})
	}
	store.Upsert("Node", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "node"}, "status": map[string]interface{}{"allocatable": map[string]interface{}{"cpu": "4", "memory": "8Gi"}}}})
	resources := map[schema.GroupVersionResource]string{{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "pods"}: "PodMetricsList", {Group: "metrics.k8s.io", Version: "v1beta1", Resource: "nodes"}: "NodeMetricsList"}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), resources)
	for _, u := range []*unstructured.Unstructured{sampleObject("Pod", "a", "app"), sampleObject("Pod", "b", "app"), sampleObject("Node", "", "node")} {
		resourceName := "pods"
		if u.GetKind() == "NodeMetrics" {
			resourceName = "nodes"
		}
		if err := client.Tracker().Create(schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: resourceName}, u, u.GetNamespace()); err != nil {
			panic(err)
		}
	}
	return New(client, store), client
}
func TestMetricsCollectionQuantitiesScopesAndBudgets(t *testing.T) {
	service, _ := fixture()
	service.refresh(context.Background())
	result := service.Snapshot("Pod", "a", "app", 100, 0)
	if result.Status != "available" || result.Total != 1 || len(result.Items) != 1 {
		t.Fatalf("%+v", result)
	}
	sample := result.Items[0]
	if *sample.Usage.CPUMilliCores < 123.45 || *sample.Usage.CPUMilliCores > 123.46 || *sample.Usage.MemoryBytes != 64*1024*1024 || *sample.Requests.CPUMilliCores != 250 || *sample.Limits.CPUMilliCores != 1000 {
		t.Fatalf("%+v", sample)
	}
	if sample.WindowSeconds != 30 || sample.Stale || sample.Timestamp.IsZero() {
		t.Fatal(sample)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "SECRET-SENTINEL") {
		t.Fatal("raw Pod spec leaked")
	}
	nodes := service.Snapshot("Node", "", "node", 1, 0)
	if nodes.Total != 1 || *nodes.Items[0].Allocatable.CPUMilliCores != 4000 {
		t.Fatal(nodes)
	}
	all := service.Snapshot("", "", "", 1, 1)
	if all.Total != 3 || len(all.Items) != 1 {
		t.Fatal(all)
	}
	if empty := service.Snapshot("Pod", "missing", "", 10, 0); empty.Total != 0 || empty.Status != "unavailable" {
		t.Fatal(empty)
	}
}
func TestInvalidMetricsSampleIsSkippedAndReported(t *testing.T) {
	service, client := fixture()
	bad := sampleObject("Pod", "c", "bad")
	bad.Object["timestamp"] = "not-a-time"
	gvr := schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "pods"}
	if err := client.Tracker().Create(gvr, bad, "c"); err != nil {
		t.Fatal(err)
	}
	service.refresh(context.Background())
	result := service.Snapshot("Pod", "", "", 100, 0)
	if result.Status != "partial" || result.Total != 2 {
		t.Fatalf("invalid sample should not hide valid samples: %+v", result)
	}
	if !result.Kinds["Pod"].Truncated || result.Kinds["Pod"].Reason == "" {
		t.Fatalf("invalid sample was not reported as incomplete: %+v", result.Kinds["Pod"])
	}
}

func TestForbiddenMetricsDropCachedSamplesAndRecover(t *testing.T) {
	service, client := fixture()
	service.refresh(context.Background())
	forbidden := true
	client.PrependReactor("list", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		if forbidden {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "metrics.k8s.io", Resource: "pods"}, "", nil)
		}
		return false, nil, nil
	})
	service.refresh(context.Background())
	result := service.Snapshot("", "", "", 100, 0)
	if result.Status != "partial" || result.Total != 1 || !strings.Contains(result.Kinds["Pod"].Reason, "denied") {
		t.Fatal(result)
	}
	forbidden = false
	service.refresh(context.Background())
	if result = service.Snapshot("Pod", "", "", 100, 0); result.Status != "available" || result.Total != 2 {
		t.Fatal(result)
	}
}
func TestStaleAndReplacedSamplesAreExplicit(t *testing.T) {
	service, _ := fixture()
	service.refresh(context.Background())
	data := service.data["Pod"]
	data.items[0].Timestamp = time.Now().Add(-3 * time.Minute)
	service.data["Pod"] = data
	result := service.Snapshot("Pod", "", "", 100, 0)
	if result.Status != "stale" || !result.Items[0].Stale {
		t.Fatal(result)
	}
	pod := service.store.Objects()[1]
	for _, u := range service.store.Objects() {
		if u.GetKind() == "Pod" && u.GetNamespace() == "a" {
			pod = u
		}
	}
	pod.SetCreationTimestamp(metav1.NewTime(time.Now()))
	service.store.Upsert("Pod", pod)
	if result = service.Snapshot("Pod", "a", "app", 100, 0); result.Total != 0 {
		t.Fatal("previous Pod incarnation metrics reused", result)
	}
}
func TestMissingAndInvalidQuantities(t *testing.T) {
	for _, values := range []map[string]string{{"cpu": "invalid", "memory": "1Mi"}, {"cpu": "-1", "memory": "1Mi"}, {"memory": "-1"}, {"memory": "999999999999999999999Gi"}} {
		if _, err := quantities(values); err == nil {
			t.Fatal("invalid quantity accepted", values)
		}
	}
	values, err := quantities(map[string]string{})
	if err != nil || values.CPUMilliCores != nil || values.MemoryBytes != nil {
		t.Fatal("missing quantity fabricated", values, err)
	}
	u := sampleObject("Pod", "a", "app")
	u.Object["timestamp"] = "not-a-time"
	if _, err := decode(u, "Pod"); err == nil {
		t.Fatal("invalid timestamp accepted")
	}
}
func TestUnlimitedContainerDoesNotBecomeFinitePodLimit(t *testing.T) {
	service, _ := fixture()
	var pod *unstructured.Unstructured
	for _, u := range service.store.Objects() {
		if u.GetKind() == "Pod" && u.GetNamespace() == "a" {
			pod = u
		}
	}
	_ = unstructured.SetNestedSlice(pod.Object, []interface{}{map[string]interface{}{"name": "app", "resources": map[string]interface{}{"limits": map[string]interface{}{"cpu": "1", "memory": "128Mi"}}}, map[string]interface{}{"name": "unlimited"}}, "spec", "containers")
	sample, _ := decode(sampleObject("Pod", "a", "app"), "Pod")
	enrich(&sample, pod)
	if sample.Limits.CPUMilliCores != nil || sample.Limits.MemoryBytes != nil || *sample.Containers[0].Limits.CPUMilliCores != 1000 {
		t.Fatal(sample)
	}
}
func TestMetricsWorkerShutsDown(t *testing.T) {
	service, _ := fixture()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); service.Run(ctx) }()
	deadline := time.After(2 * time.Second)
	for service.Snapshot("Pod", "a", "", 10, 0).Status != "available" {
		select {
		case <-deadline:
			cancel()
			t.Fatal("worker did not collect samples")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
	if result := (*Service)(nil).Snapshot("", "", "", 100, 0); result.Status != "disabled" || len(result.Items) != 0 {
		t.Fatal(result)
	}
}
