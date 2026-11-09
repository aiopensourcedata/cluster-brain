package cluster

import (
	"fmt"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func BenchmarkStoreObjects(b *testing.B) {
	store := New()
	for i := 0; i < 1000; i++ {
		store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{
			"metadata": map[string]interface{}{"name": fmt.Sprintf("pod-%04d", i), "namespace": "apps", "uid": fmt.Sprintf("uid-%04d", i)},
			"status":   map[string]interface{}{"phase": "Running"},
		}})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := len(store.Objects()); got != 1000 {
			b.Fatalf("objects=%d", got)
		}
	}
}
