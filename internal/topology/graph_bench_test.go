package topology

import (
	"fmt"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func BenchmarkBuild(b *testing.B) {
	objects := make([]*unstructured.Unstructured, 0, 900)
	for i := 0; i < 100; i++ {
		objects = append(objects,
			object(fmt.Sprintf(`{"kind":"Deployment","metadata":{"name":"dep-%03d","namespace":"apps","uid":"dep-%03d"}}`, i, i)),
			object(fmt.Sprintf(`{"kind":"ReplicaSet","metadata":{"name":"rs-%03d","namespace":"apps","uid":"rs-%03d","ownerReferences":[{"kind":"Deployment","name":"dep-%03d","uid":"dep-%03d"}]}}`, i, i, i, i)),
			object(fmt.Sprintf(`{"kind":"Pod","metadata":{"name":"pod-%03d","namespace":"apps","uid":"pod-%03d","labels":{"app":"app-%03d"},"ownerReferences":[{"kind":"ReplicaSet","name":"rs-%03d","uid":"rs-%03d"}]}}`, i, i, i, i, i)),
			object(fmt.Sprintf(`{"kind":"Service","metadata":{"name":"svc-%03d","namespace":"apps"},"spec":{"selector":{"app":"app-%03d"}}}`, i, i)),
			object(fmt.Sprintf(`{"kind":"EndpointSlice","metadata":{"name":"ep-%03d","namespace":"apps","labels":{"kubernetes.io/service-name":"svc-%03d"}},"endpoints":[{"targetRef":{"kind":"Pod","name":"pod-%03d","uid":"pod-%03d"}}]}`, i, i, i, i)),
		)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Build(objects)
	}
}
