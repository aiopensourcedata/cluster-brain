package topology

import (
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"strings"
	"testing"
)

func object(raw string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	if err := u.UnmarshalJSON([]byte(raw)); err != nil {
		panic(err)
	}
	return u
}
func TestEvidenceAndNamespaceIsolation(t *testing.T) {
	objects := []*unstructured.Unstructured{
		object(`{"kind":"Deployment","metadata":{"name":"app","namespace":"a","uid":"deployment"}}`),
		object(`{"kind":"ReplicaSet","metadata":{"name":"app-rs","namespace":"a","uid":"rs","ownerReferences":[{"kind":"Deployment","name":"app","uid":"deployment"}]}}`),
		object(`{"kind":"Pod","metadata":{"name":"app-pod","namespace":"a","uid":"pod","labels":{"app":"test"},"ownerReferences":[{"kind":"ReplicaSet","name":"app-rs","uid":"rs"}]},"spec":{"containers":[{"name":"app","env":[{"name":"PASSWORD","valueFrom":{"secretKeyRef":{"name":"db","key":"SENSITIVE-KEY"}}}]}]}}`),
		object(`{"kind":"Pod","metadata":{"name":"other","namespace":"b","uid":"other","labels":{"app":"test"},"ownerReferences":[{"kind":"Deployment","name":"app","uid":"deployment"}]}}`),
		object(`{"kind":"Service","metadata":{"name":"web","namespace":"a"},"spec":{"selector":{"app":"test"}}}`),
		object(`{"kind":"EndpointSlice","metadata":{"name":"web-ep","namespace":"a","labels":{"kubernetes.io/service-name":"web"}},"endpoints":[{"targetRef":{"kind":"Pod","name":"app-pod","uid":"pod"}},{"targetRef":{"kind":"Pod","name":"other","uid":"other"}}]}`),
		object(`{"kind":"Ingress","metadata":{"name":"route","namespace":"a"},"spec":{"defaultBackend":{"service":{"name":"web","port":{"number":80}}}}}`),
	}
	g := Build(objects)
	sources := map[string]bool{}
	for _, e := range g.Edges {
		if strings.Contains(e.Target, "other") {
			t.Fatal("cross-namespace relationship")
		}
		sources[e.Evidence] = true
	}
	for _, e := range []string{"metadata.ownerReferences.uid", "spec.selector matches metadata.labels", "EndpointSlice targetRef.uid: web-ep", "Ingress backend.service", "spec reference (existence unverified)"} {
		if !sources[e] {
			t.Errorf("missing evidence %s", e)
		}
	}
	raw, _ := json.Marshal(g)
	if strings.Contains(string(raw), "SENSITIVE-KEY") {
		t.Fatal("secret reference key leaked")
	}
	for _, n := range g.Nodes {
		if n.ID == cluster.ID("Secret", "a", "db") && n.Status != "Reference only" {
			t.Fatal("reference target asserted to exist")
		}
	}
}
func TestRejectStaleOwnerUIDAndEmptyServiceSelector(t *testing.T) {
	g := Build([]*unstructured.Unstructured{object(`{"kind":"Deployment","metadata":{"name":"app","namespace":"a","uid":"new"}}`), object(`{"kind":"Pod","metadata":{"name":"app","namespace":"a","uid":"pod","ownerReferences":[{"kind":"Deployment","name":"app","uid":"old"}]}}`), object(`{"kind":"Service","metadata":{"name":"empty","namespace":"a"},"spec":{"selector":{}}}`)})
	if len(g.Edges) != 0 {
		t.Fatal("stale UID or empty selector produced an edge")
	}
}

func TestStorageTopologyRequiresVerifiedClaimBinding(t *testing.T) {
	objects := []*unstructured.Unstructured{
		object(`{"kind":"PersistentVolumeClaim","metadata":{"name":"data","namespace":"apps","uid":"claim-uid"},"spec":{"volumeName":"pv-data","storageClassName":"fast"},"status":{"phase":"Bound"}}`),
		object(`{"kind":"PersistentVolume","metadata":{"name":"pv-data","uid":"pv-uid"},"spec":{"claimRef":{"namespace":"apps","name":"data","uid":"claim-uid"},"storageClassName":"fast"},"status":{"phase":"Bound"}}`),
		object(`{"kind":"StorageClass","metadata":{"name":"fast"},"provisioner":"example.csi.test"}`),
		object(`{"kind":"Pod","metadata":{"name":"consumer","namespace":"apps","uid":"pod-uid"},"spec":{"volumes":[{"name":"data","persistentVolumeClaim":{"claimName":"data"}}]}}`),
		object(`{"kind":"VolumeAttachment","metadata":{"name":"attach-data","uid":"attachment-uid"},"spec":{"source":{"persistentVolumeName":"pv-data"},"nodeName":"worker-a"},"status":{"attached":true}}`),
		object(`{"kind":"Node","metadata":{"name":"worker-a","uid":"node-uid"},"status":{"conditions":[{"type":"Ready","status":"True"}]}}`),
		object(`{"kind":"PersistentVolumeClaim","metadata":{"name":"pending","namespace":"apps","uid":"pending-uid"},"spec":{"storageClassName":"fast"},"status":{"phase":"Pending"}}`),
		object(`{"kind":"PersistentVolume","metadata":{"name":"stale-pv","uid":"stale-pv-uid"},"spec":{"claimRef":{"namespace":"apps","name":"data","uid":"old-claim-uid"},"storageClassName":"fast"},"status":{"phase":"Bound"}}`),
	}
	g := Build(objects)
	edges := map[string]bool{}
	for _, edge := range g.Edges {
		if edge.Confidence != "confirmed" {
			t.Fatalf("storage API evidence should be confirmed: %+v", edge)
		}
		edges[edge.Source+" -> "+edge.Target] = true
	}
	for _, expected := range []string{
		"PersistentVolumeClaim/apps/data -> PersistentVolume//pv-data",
		"PersistentVolumeClaim/apps/data -> StorageClass//fast",
		"PersistentVolume//pv-data -> StorageClass//fast",
		"Pod/apps/consumer -> PersistentVolumeClaim/apps/data",
		"PersistentVolume//pv-data -> VolumeAttachment//attach-data",
		"VolumeAttachment//attach-data -> Node//worker-a",
	} {
		if !edges[expected] {
			t.Errorf("missing verified storage relationship %q: %+v", expected, g.Edges)
		}
	}
	if edges["PersistentVolumeClaim/apps/pending -> PersistentVolume//pv-data"] || edges["PersistentVolumeClaim/apps/data -> PersistentVolume//stale-pv"] {
		t.Fatalf("pending or stale claim reference became a relationship: %+v", g.Edges)
	}
}
