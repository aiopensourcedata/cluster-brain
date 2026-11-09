package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type fakeLogs struct {
	calls  int
	onRead func()
}

func (f *fakeLogs) Read(context.Context, cluster.LogRequest) (cluster.LogResult, error) {
	f.calls++
	if f.onRead != nil {
		f.onRead()
	}
	return cluster.LogResult{Text: "password=not-shared"}, nil
}
func fixture() *Registry {
	s := cluster.New()
	for _, ns := range []string{"team", "other"} {
		s.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "app", "namespace": ns, "uid": ns}, "spec": map[string]interface{}{"containers": []interface{}{map[string]interface{}{"name": "app", "image": "app:v1", "env": []interface{}{map[string]interface{}{"name": "PASSWORD", "value": "literal-secret"}}}}}, "status": map[string]interface{}{"phase": "Pending"}}})
	}
	return &Registry{Store: s, Logs: &fakeLogs{}, LogsEnabled: true}
}
func TestTargetValidationSupportsClusterScopedKinds(t *testing.T) {
	for _, kind := range []string{"Node", "Namespace", "PersistentVolume", "StorageClass", "VolumeAttachment", "CustomResourceDefinition"} {
		if err := (Target{Kind: kind, Name: "example"}).Validate(); err != nil {
			t.Errorf("cluster-scoped %s rejected: %v", kind, err)
		}
		if err := (Target{Kind: kind, Namespace: "team", Name: "example"}).Validate(); err == nil {
			t.Errorf("cluster-scoped %s accepted a namespace", kind)
		}
	}
	for _, kind := range []string{"Pod", "Service", "Deployment", "PersistentVolumeClaim"} {
		if err := (Target{Kind: kind, Namespace: "team", Name: "example"}).Validate(); err != nil {
			t.Errorf("namespaced %s rejected: %v", kind, err)
		}
		if err := (Target{Kind: kind, Name: "example"}).Validate(); err == nil {
			t.Errorf("namespaced %s accepted an empty namespace", kind)
		}
	}
}

func TestToolsRejectUnauthorizedAndUnknownCalls(t *testing.T) {
	r := fixture()
	target := Target{Kind: "Pod", Namespace: "team", Name: "app"}
	if _, err := r.Execute(context.Background(), policy.Principal{}, "resource_status", target, false); !errors.Is(err, ErrForbidden) {
		t.Fatal("unauthenticated tool allowed")
	}
	if _, err := r.Execute(context.Background(), policy.Operator(), "delete_pod", target, false); err == nil {
		t.Fatal("unknown tool accepted")
	}
	if _, err := r.Execute(context.Background(), policy.Operator(), "recent_changes", target, false); err == nil {
		t.Fatal("removed tool accepted")
	}
	if _, err := r.Execute(context.Background(), policy.Operator(), "logs", target, false); !errors.Is(err, ErrForbidden) {
		t.Fatal("log sharing bypassed")
	}
	status, err := r.Execute(context.Background(), policy.Operator(), "resource_status", target, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(status.Data), "literal-secret") || strings.Contains(string(status.Data), "other") {
		t.Fatal("unrelated or secret data leaked")
	}
	if _, err := r.Execute(context.Background(), policy.Operator(), "resource_status", Target{Kind: "Secret", Namespace: "team", Name: "app"}, false); err == nil {
		t.Fatal("Secret tool access accepted")
	}
}
func TestLogValidationOccursBeforeClientInvocation(t *testing.T) {
	r := fixture()
	target := Target{Kind: "Pod", Namespace: "team", Name: "app"}
	reader := r.Logs.(*fakeLogs)
	for _, tc := range []struct {
		container string
		lines     int
	}{{"", 100}, {"unknown", 100}, {"app", 501}, {"app", 0}} {
		if _, err := r.ReadLogs(context.Background(), policy.Operator(), target, tc.container, tc.lines, false); err == nil {
			t.Fatal("invalid logs accepted")
		}
	}
	if reader.calls != 0 {
		t.Fatal("invalid input reached Kubernetes")
	}
	result, err := r.ReadLogs(context.Background(), policy.Operator(), target, "app", 100, false)
	if err != nil || strings.Contains(result.Text, "not-shared") {
		t.Fatal("log evidence was not sanitized")
	}
	r.LogsEnabled = false
	if _, err := r.ReadLogs(context.Background(), policy.Operator(), target, "app", 100, false); err == nil {
		t.Fatal("disabled logs allowed")
	}
}

func TestSingleResourceToolsPinUIDAndStillAuthorize(t *testing.T) {
	r := fixture()
	target := Target{Kind: "Pod", Namespace: "team", Name: "app"}
	ctx := context.Background()
	if _, err := r.ExecuteForUID(ctx, policy.Operator(), "resource_status", target, "team", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ExecuteForUID(ctx, policy.Principal{}, "resource_status", target, "team", false); !errors.Is(err, ErrForbidden) {
		t.Fatal("UID bypassed authorization", err)
	}
	if _, err := r.ExecuteForUID(ctx, policy.Operator(), "logs", target, "team", false); !errors.Is(err, ErrForbidden) {
		t.Fatal("UID bypassed log consent", err)
	}
	u, _ := r.Store.Get("Pod", "team", "app")
	u.SetUID("replacement")
	r.Store.Upsert("Pod", u)
	for _, uid := range []string{"team", ""} {
		if _, err := r.ExecuteForUID(ctx, policy.Operator(), "logs", target, uid, true); !errors.Is(err, ErrScopeChanged) {
			t.Fatal("replacement accepted", err)
		}
	}
	if r.Logs.(*fakeLogs).calls != 0 {
		t.Fatal("replacement Pod logs were fetched")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.ExecuteForUID(canceled, policy.Operator(), "resource_status", target, "replacement", false); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
}

func TestToolDiscardsOutputWhenCachedUIDChangesDuringRead(t *testing.T) {
	r := fixture()
	r.Logs.(*fakeLogs).onRead = func() {
		u, _ := r.Store.Get("Pod", "team", "app")
		u.SetUID("replacement")
		r.Store.Upsert("Pod", u)
	}
	e, err := r.ExecuteForUID(context.Background(), policy.Operator(), "logs", Target{Kind: "Pod", Namespace: "team", Name: "app"}, "team", true)
	if !errors.Is(err, ErrScopeChanged) || len(e.Data) != 0 {
		t.Fatal("output from an overlapping replacement was retained", e, err)
	}
}
