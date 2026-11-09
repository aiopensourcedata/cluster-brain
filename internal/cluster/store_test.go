package cluster

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestSummaryExcludesSensitiveFields(t *testing.T) {
	u := &unstructured.Unstructured{Object: map[string]interface{}{"kind": "Pod", "metadata": map[string]interface{}{"name": "example", "namespace": "a", "annotations": map[string]interface{}{"sensitive": "CREDENTIAL-SENTINEL"}}, "spec": map[string]interface{}{"containers": []interface{}{map[string]interface{}{"name": "app", "image": "app:v1", "env": []interface{}{map[string]interface{}{"name": "PASSWORD", "value": "CREDENTIAL-SENTINEL"}}}}}, "status": map[string]interface{}{"phase": "Running", "conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True", "message": "CREDENTIAL-SENTINEL"}}}}}
	r := Summary(u)
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "CREDENTIAL-SENTINEL") {
		t.Fatal("sensitive field leaked")
	}
	if r.Status != "Ready" || len(r.Containers) != 1 {
		t.Fatalf("bad summary: %+v", r)
	}
	u.Object["status"] = map[string]interface{}{"phase": "Running"}
	if Summary(u).Status != "NotReady" {
		t.Fatal("running pod without readiness reported as ready")
	}
}

func TestDisruptionPolicySummaryUsesPublicStatusOnly(t *testing.T) {
	pdb := &unstructured.Unstructured{Object: map[string]interface{}{
		"kind":     "PodDisruptionBudget",
		"metadata": map[string]interface{}{"name": "web", "namespace": "team"},
		"status":   map[string]interface{}{"currentHealthy": int64(1), "desiredHealthy": int64(2), "disruptionsAllowed": int64(0), "expectedPods": int64(3)},
	}}
	if got := Summary(pdb).Status; got != "1/2 healthy · 0 disruptions allowed" {
		t.Fatalf("unexpected PDB status summary: %q", got)
	}
	pdb.Object["status"] = map[string]interface{}{}
	if got := Summary(pdb).Status; got != "Reconciling" {
		t.Fatalf("uninitialized PDB should reconcile, got %q", got)
	}

	for _, kind := range []string{"ResourceQuota", "LimitRange"} {
		policy := &unstructured.Unstructured{Object: map[string]interface{}{"kind": kind, "metadata": map[string]interface{}{"name": "policy", "namespace": "team"}}}
		if got := Summary(policy).Status; got != "Configured" {
			t.Fatalf("unexpected %s summary: %q", kind, got)
		}
	}
}

func TestStorageResourceSummariesExposeObservedBindingState(t *testing.T) {
	for _, test := range []struct {
		kind, raw, want string
	}{
		{"PersistentVolumeClaim", `{"kind":"PersistentVolumeClaim","metadata":{"name":"data"},"status":{"phase":"Bound"}}`, "Bound"},
		{"PersistentVolumeClaim", `{"kind":"PersistentVolumeClaim","metadata":{"name":"data"}}`, "Pending"},
		{"PersistentVolume", `{"kind":"PersistentVolume","metadata":{"name":"pv"},"status":{"phase":"Released"}}`, "Released"},
		{"StorageClass", `{"kind":"StorageClass","metadata":{"name":"fast"},"provisioner":"example.csi.test"}`, "example.csi.test"},
		{"VolumeAttachment", `{"kind":"VolumeAttachment","metadata":{"name":"attach"},"status":{"attached":true}}`, "Attached"},
	} {
		u := &unstructured.Unstructured{}
		if err := u.UnmarshalJSON([]byte(test.raw)); err != nil {
			t.Fatal(err)
		}
		u.SetKind(test.kind)
		if got := Summary(u).Status; got != test.want {
			t.Errorf("Summary(%s).Status=%q, want %q", test.kind, got, test.want)
		}
	}
}

func TestEventsSupportsCurrentEventsAPIShape(t *testing.T) {
	event := &unstructured.Unstructured{Object: map[string]interface{}{
		"kind":            "Event",
		"metadata":        map[string]interface{}{"name": "scheduled", "namespace": "team", "uid": "event-uid"},
		"regarding":       map[string]interface{}{"kind": "Pod", "name": "web", "namespace": "team", "uid": "pod-uid"},
		"type":            "Warning",
		"reason":          "FailedScheduling",
		"note":            "Insufficient cpu",
		"eventTime":       "2026-10-28T10:00:00Z",
		"series":          map[string]interface{}{"lastObservedTime": "2026-10-28T12:00:00Z"},
		"count":           int64(42),
		"deprecatedCount": int64(39),
	}}
	items := Events([]*unstructured.Unstructured{event}, "team", "pod-uid")
	if len(items) != 1 || items[0].ResourceID != "Pod/team/web" || items[0].Reason != "FailedScheduling" || items[0].Message != "Insufficient cpu" || items[0].Time != "2026-10-28T12:00:00Z" || items[0].Count != 42 || items[0].FirstSeen != "2026-10-28T10:00:00Z" {
		t.Fatalf("current event fields were not normalized: %+v", items)
	}
	if got := Events([]*unstructured.Unstructured{event}, "team", "other-pod"); len(got) != 0 {
		t.Fatalf("event UID filter was ignored: %+v", got)
	}
}

func TestEventsSanitizeUntrustedMessages(t *testing.T) {
	event := &unstructured.Unstructured{Object: map[string]interface{}{
		"kind":          "Event",
		"metadata":      map[string]interface{}{"name": "scheduled", "namespace": "team", "uid": "event-uid"},
		"regarding":     map[string]interface{}{"kind": "Pod", "name": "web", "namespace": "team", "uid": "pod-uid"},
		"type":          "Warning",
		"reason":        "FailedScheduling",
		"note":          "password=secret\x00value",
		"lastTimestamp": "2026-10-28T12:00:00Z",
	}}
	items := Events([]*unstructured.Unstructured{event}, "team", "pod-uid")
	if len(items) != 1 {
		t.Fatalf("event not normalized: %+v", items)
	}
	if strings.Contains(items[0].Message, "secret") || strings.Contains(items[0].Message, "\x00") {
		t.Fatalf("untrusted event message was not sanitized: %q", items[0].Message)
	}
}

func TestUpsertClearsHistoricalWatchError(t *testing.T) {
	s := New()
	s.watchErrors["Pod"] = time.Now().UTC().Format(time.RFC3339)
	s.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": "team", "uid": "uid-1"}}})
	if _, _, warnings := s.SyncStatus(); warnings["Pod"] != "" {
		t.Fatalf("historical watch error survived a delivered event: %+v", warnings)
	}
}

func TestForbiddenInformerRemainsUnsynced(t *testing.T) {
	lists := map[schema.GroupVersionResource]string{}
	for _, d := range Definitions {
		lists[d.GVR] = d.Kind + "List"
	}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists)
	client.PrependReactor("list", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", nil)
	})
	store := New()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { store.Run(ctx, client); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, func() bool { _, _, errors := store.SyncStatus(); return errors["Pod"] != "" })
	ready, states, _ := store.SyncStatus()
	if ready || states["Pod"] {
		t.Fatal("forbidden informer reported ready")
	}
}
func TestInformerIntegrationWatchAndShutdown(t *testing.T) {
	lists := map[schema.GroupVersionResource]string{}
	for _, d := range Definitions {
		lists[d.GVR] = d.Kind + "List"
	}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists)
	store := New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { store.Run(ctx, client); close(done) }()
	waitFor(t, func() bool { ready, _, _ := store.SyncStatus(); return ready })
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	pod := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "v1", "kind": "Pod", "metadata": map[string]interface{}{"name": "live", "namespace": "default", "uid": "test-uid"}, "status": map[string]interface{}{"phase": "Pending"}}}
	if _, err := client.Resource(gvr).Namespace("default").Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(store.Objects()) == 1 && Summary(store.Objects()[0]).Status == "Pending" })
	pod.Object["status"] = map[string]interface{}{"phase": "Failed"}
	if _, err := client.Resource(gvr).Namespace("default").Update(ctx, pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { objs := store.Objects(); return len(objs) == 1 && Summary(objs[0]).Status == "Failed" })
	if err := client.Resource(gvr).Namespace("default").Delete(ctx, "live", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(store.Objects()) == 0 })
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("informers failed to shut down")
	}
}

func TestTLSSecretInformerCachesOnlySanitizedCertificateMetadata(t *testing.T) {
	lists := map[schema.GroupVersionResource]string{}
	for _, d := range Definitions {
		lists[d.GVR] = d.Kind + "List"
	}
	secretGVR := schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	lists[secretGVR] = "SecretList"
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists)
	store := New()
	store.EnableTLSCertificateTracking()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { store.Run(ctx, client); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, func() bool { ready, _, _ := store.SyncStatus(); return ready })
	secret := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "v1", "kind": "Secret", "type": "kubernetes.io/tls", "metadata": map[string]interface{}{"name": "edge-cert", "namespace": "team", "annotations": map[string]interface{}{"credential": "ANNOTATION-SENTINEL"}}, "data": map[string]interface{}{"tls.crt": "bm90LWEtY2VydGlmaWNhdGU=", "tls.key": "UFJJVkFURS1LRVktU0VOVElORUw="}}}
	if _, err := client.Resource(secretGVR).Namespace("team").Create(ctx, secret, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, ok := store.Get("Secret", "team", "edge-cert"); return ok })
	current, _ := store.Get("Secret", "team", "edge-cert")
	raw, _ := json.Marshal(current.Object)
	for _, sentinel := range []string{"PRIVATE-KEY-SENTINEL", "ANNOTATION-SENTINEL", "tls.key"} {
		if strings.Contains(string(raw), sentinel) {
			t.Fatalf("sensitive Secret data retained: %s", sentinel)
		}
	}
	store.mu.RLock()
	secretInformer := store.informers["Secret"]
	store.mu.RUnlock()
	for _, cached := range secretInformer.GetStore().List() {
		cachedJSON, _ := json.Marshal(cached)
		if strings.Contains(string(cachedJSON), "UFJJVkFURS1LRVktU0VOVElORUw=") || strings.Contains(string(cachedJSON), "ANNOTATION-SENTINEL") || strings.Contains(string(cachedJSON), "tls.key") {
			t.Fatal("raw Secret reached the informer cache")
		}
	}
}

func TestCertManagerInformerStartsOnlyForEstablishedCRDAndCachesSafeStatus(t *testing.T) {
	lists := map[schema.GroupVersionResource]string{}
	for _, d := range Definitions {
		lists[d.GVR] = d.Kind + "List"
	}
	crdGVR := schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}
	certGVR := schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	lists[certGVR] = "CertificateList"
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	crd := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition", "metadata": map[string]interface{}{"name": "certificates.cert-manager.io"}, "status": map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Established", "status": "True"}}}}}
	if _, err := client.Resource(crdGVR).Create(ctx, crd, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	certificate := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "cert-manager.io/v1", "kind": "Certificate", "metadata": map[string]interface{}{"name": "edge", "namespace": "team", "annotations": map[string]interface{}{"secret": "ANNOTATION-SENTINEL"}}, "spec": map[string]interface{}{"dnsNames": []interface{}{"SENSITIVE-DNS-SENTINEL"}}, "status": map[string]interface{}{"notAfter": "2026-11-01T00:00:00Z", "conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "True", "reason": "Issued", "message": "STATUS-MESSAGE-SENTINEL"}}}}}
	if _, err := client.Resource(certGVR).Namespace("team").Create(ctx, certificate, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	store := New()
	store.EnableCertManagerCertificateTracking()
	done := make(chan struct{})
	go func() { store.Run(ctx, client); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, func() bool {
		ready, _, _ := store.SyncStatus()
		_, found := store.Get("Certificate", "team", "edge")
		return ready && found
	})
	current, _ := store.Get("Certificate", "team", "edge")
	raw, _ := json.Marshal(current.Object)
	for _, sensitive := range []string{"spec", "ANNOTATION-SENTINEL", "SENSITIVE-DNS-SENTINEL", "STATUS-MESSAGE-SENTINEL"} {
		if strings.Contains(string(raw), sensitive) {
			t.Fatalf("sensitive Certificate field retained: %s", sensitive)
		}
	}
	if expiry, found, _ := unstructured.NestedString(current.Object, "status", "notAfter"); !found || expiry != "2026-11-01T00:00:00Z" {
		t.Fatalf("sanitized expiry missing: %q", expiry)
	}
}

func TestMissingCertManagerCRDDoesNotBlockCoreReadiness(t *testing.T) {
	lists := map[schema.GroupVersionResource]string{}
	for _, d := range Definitions {
		lists[d.GVR] = d.Kind + "List"
	}
	client := fake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists)
	store := New()
	store.EnableCertManagerCertificateTracking()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { store.Run(ctx, client); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, func() bool { ready, _, _ := store.SyncStatus(); return ready })
	_, states, _ := store.SyncStatus()
	if _, exists := states["Certificate"]; exists {
		t.Fatal("missing cert-manager CRD should not start an informer")
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestGetReturnsIsolatedSnapshot(t *testing.T) {
	store := New()
	store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": "team"}}})
	u, ok := store.Get("Pod", "team", "app")
	if !ok {
		t.Fatal("cached object missing")
	}
	u.SetName("changed")
	current, _ := store.Get("Pod", "team", "app")
	if current.GetName() != "app" {
		t.Fatal("caller mutated cache")
	}
	if _, ok := store.Get("Pod", "other", "app"); ok {
		t.Fatal("lookup crossed namespace")
	}
}

func TestEventTimelineAcrossAPIGenerations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields map[string]interface{}
	}{
		{"legacy repeat", map[string]interface{}{"eventTime": "2026-10-28T10:00:00Z", "lastTimestamp": "2026-10-28T12:00:00Z"}},
		{"series repeat", map[string]interface{}{"eventTime": "2026-10-28T10:00:00Z", "series": map[string]interface{}{"lastObservedTime": "2026-10-28T12:00:00Z"}}},
		{"deprecated fields", map[string]interface{}{"deprecatedFirstTimestamp": "2026-10-28T10:00:00Z", "deprecatedLastTimestamp": "2026-10-28T12:00:00Z"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fields["kind"] = "Event"
			events := Events([]*unstructured.Unstructured{{Object: tc.fields}}, "", "")
			if len(events) != 1 || events[0].FirstSeen != "2026-10-28T10:00:00Z" || events[0].Time != "2026-10-28T12:00:00Z" {
				t.Fatalf("incorrect timeline: %+v", events)
			}
		})
	}
}
