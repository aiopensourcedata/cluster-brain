package findings

import (
	"fmt"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func BenchmarkScan(b *testing.B) {
	objects := make([]*unstructured.Unstructured, 0, 1000)
	for i := 0; i < 1000; i++ {
		objects = append(objects, object("Pod", fmt.Sprintf("pod-%04d", i), map[string]interface{}{"phase": "Running"}))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Scan(objects, nil, time.Now())
	}
}
