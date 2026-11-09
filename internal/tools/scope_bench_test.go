package tools

import (
	"fmt"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func BenchmarkScope(b *testing.B) {
	registry := fixture()
	registry.Store.Upsert("Deployment", &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{"name": "root", "namespace": "team", "uid": "root"},
	}})
	registry.Store.Upsert("ReplicaSet", &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{"name": "root-rs", "namespace": "team", "uid": "root-rs", "ownerReferences": []interface{}{map[string]interface{}{"kind": "Deployment", "name": "root", "uid": "root"}}},
	}})
	for i := 0; i < 500; i++ {
		registry.Store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{
			"metadata": map[string]interface{}{"name": fmt.Sprintf("pod-%04d", i), "namespace": "team", "uid": fmt.Sprintf("pod-%04d", i), "ownerReferences": []interface{}{map[string]interface{}{"kind": "ReplicaSet", "name": "root-rs", "uid": "root-rs"}}},
			"status":   map[string]interface{}{"phase": "Running"},
		}})
	}
	root := Target{Kind: "Deployment", Namespace: "team", Name: "root"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := registry.Scope(policy.Operator(), root, true); err != nil {
			b.Fatal(err)
		}
	}
}
