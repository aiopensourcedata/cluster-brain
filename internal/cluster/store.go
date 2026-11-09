// Package cluster owns informer lifecycle and Kubernetes connectivity.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/certificates"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/tools/cache"
)

type Definition struct {
	Kind string
	GVR  schema.GroupVersionResource
}

// clusterScopedKinds lists supported kinds that do not have a namespace.
// Keep it next to Definitions so target validation and informers cannot drift.
var clusterScopedKinds = map[string]bool{
	"Node":                     true,
	"Namespace":                true,
	"PersistentVolume":         true,
	"StorageClass":             true,
	"VolumeAttachment":         true,
	"CustomResourceDefinition": true,
}

// ClusterScoped reports whether a supported kind is cluster-scoped.
func ClusterScoped(kind string) bool { return clusterScopedKinds[kind] }

var Definitions = []Definition{
	{"Node", schema.GroupVersionResource{Version: "v1", Resource: "nodes"}},
	{"Namespace", schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}},
	{"Pod", schema.GroupVersionResource{Version: "v1", Resource: "pods"}},
	{"Service", schema.GroupVersionResource{Version: "v1", Resource: "services"}},
	{"Deployment", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}},
	{"ReplicaSet", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}},
	{"StatefulSet", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}},
	{"DaemonSet", schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "daemonsets"}},
	{"Job", schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}},
	{"CronJob", schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "cronjobs"}},
	{"Ingress", schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}},
	{"EndpointSlice", schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}},
	{"Event", schema.GroupVersionResource{Version: "v1", Resource: "events"}},
	{"LimitRange", schema.GroupVersionResource{Version: "v1", Resource: "limitranges"}},
	{"ResourceQuota", schema.GroupVersionResource{Version: "v1", Resource: "resourcequotas"}},
	{"PodDisruptionBudget", schema.GroupVersionResource{Group: "policy", Version: "v1", Resource: "poddisruptionbudgets"}},
	{"PersistentVolumeClaim", schema.GroupVersionResource{Version: "v1", Resource: "persistentvolumeclaims"}},
	{"PersistentVolume", schema.GroupVersionResource{Version: "v1", Resource: "persistentvolumes"}},
	{"StorageClass", schema.GroupVersionResource{Group: "storage.k8s.io", Version: "v1", Resource: "storageclasses"}},
	{"VolumeAttachment", schema.GroupVersionResource{Group: "storage.k8s.io", Version: "v1", Resource: "volumeattachments"}},
	{"NetworkPolicy", schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}},
	{"CustomResourceDefinition", schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}},
}

type Store struct {
	mu                     sync.RWMutex
	objects                map[string]*unstructured.Unstructured
	informers              map[string]cache.SharedIndexInformer
	watchErrors            map[string]string
	optionalInformers      map[string]bool
	tlsCertificateTracking bool
	certManagerTracking    bool
	expectedInformers      int
}

func New() *Store {
	return &Store{objects: map[string]*unstructured.Unstructured{}, informers: map[string]cache.SharedIndexInformer{}, watchErrors: map[string]string{}, optionalInformers: map[string]bool{}, expectedInformers: len(Definitions)}
}
func (s *Store) EnableTLSCertificateTracking() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.tlsCertificateTracking {
		s.tlsCertificateTracking = true
		s.expectedInformers++
	}
}
func (s *Store) EnableCertManagerCertificateTracking() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.certManagerTracking {
		s.certManagerTracking = true
	}
}
func ID(kind, ns, name string) string { return kind + "/" + ns + "/" + name }
func (s *Store) Upsert(kind string, u *unstructured.Unstructured) {
	c := u.DeepCopy()
	if kind == "Secret" {
		var ok bool
		c, ok = certificates.SanitizeSecret(c)
		if !ok {
			s.mu.Lock()
			delete(s.objects, ID(kind, c.GetNamespace(), c.GetName()))
			delete(s.watchErrors, kind)
			s.mu.Unlock()
			return
		}
	} else if kind == "Certificate" {
		c, _ = certificates.SanitizeCertificate(c)
	}
	c.SetKind(kind)
	s.mu.Lock()
	s.objects[ID(kind, c.GetNamespace(), c.GetName())] = c
	// A delivered event proves the informer is progressing. Clear historical
	// warnings so a recovered watch does not suppress notifications forever.
	delete(s.watchErrors, kind)
	s.mu.Unlock()
}
func (s *Store) remove(kind string, obj interface{}) {
	if t, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = t.Obj
	}
	if u, ok := obj.(*unstructured.Unstructured); ok {
		s.mu.Lock()
		delete(s.objects, ID(kind, u.GetNamespace(), u.GetName()))
		// A delete event also proves the watch is progressing.
		delete(s.watchErrors, kind)
		s.mu.Unlock()
	}
}
func (s *Store) Run(ctx context.Context, client dynamic.Interface) {
	factory := dynamicinformer.NewDynamicSharedInformerFactory(client, 0)
	s.mu.RLock()
	enabled := s.tlsCertificateTracking
	certManagerEnabled := s.certManagerTracking
	s.mu.RUnlock()
	definitions := Definitions
	if enabled {
		definitions = append(append([]Definition{}, Definitions...), Definition{"Secret", schema.GroupVersionResource{Version: "v1", Resource: "secrets"}})
	}
	if certManagerEnabled {
		ctxWithTimeout, cancel := context.WithTimeout(ctx, 5*time.Second)
		crd, err := client.Resource(schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}).Get(ctxWithTimeout, "certificates.cert-manager.io", metav1.GetOptions{})
		cancel()
		if err == nil && established(crd) {
			definitions = append(append([]Definition{}, definitions...), Definition{"Certificate", schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}})
		} else {
			s.mu.Lock()
			if err != nil && !apierrors.IsNotFound(err) {
				s.watchErrors["Certificate"] = time.Now().UTC().Format(time.RFC3339)
			}
			s.mu.Unlock()
		}
	}
	for _, d := range definitions {
		kind := d.Kind
		inf := factory.ForResource(d.GVR).Informer()
		if kind == "Secret" {
			if err := inf.SetTransform(func(obj interface{}) (interface{}, error) {
				secret, ok := obj.(*unstructured.Unstructured)
				if !ok {
					return nil, errors.New("unexpected Secret object type")
				}
				redacted, _ := certificates.SanitizeSecret(secret)
				return redacted, nil
			}); err != nil {
				s.mu.Lock()
				s.watchErrors[kind] = time.Now().UTC().Format(time.RFC3339)
				s.mu.Unlock()
				factory.Shutdown()
				return
			}
		}
		if kind == "Certificate" {
			if err := inf.SetTransform(func(obj interface{}) (interface{}, error) {
				certificate, ok := obj.(*unstructured.Unstructured)
				if !ok {
					return nil, errors.New("unexpected Certificate object type")
				}
				redacted, _ := certificates.SanitizeCertificate(certificate)
				return redacted, nil
			}); err != nil {
				s.mu.Lock()
				s.watchErrors[kind] = time.Now().UTC().Format(time.RFC3339)
				s.mu.Unlock()
				factory.Shutdown()
				return
			}
		}
		_, _ = inf.AddEventHandler(cache.ResourceEventHandlerFuncs{
			AddFunc:    func(o interface{}) { s.Upsert(kind, o.(*unstructured.Unstructured)) },
			UpdateFunc: func(_, o interface{}) { s.Upsert(kind, o.(*unstructured.Unstructured)) },
			DeleteFunc: func(o interface{}) { s.remove(kind, o) },
		})
		_ = inf.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
			s.mu.Lock()
			s.watchErrors[kind] = time.Now().UTC().Format(time.RFC3339)
			s.mu.Unlock()
		})
		s.mu.Lock()
		s.informers[kind] = inf
		if kind == "Certificate" {
			s.optionalInformers[kind] = true
		}
		s.mu.Unlock()
	}
	factory.Start(ctx.Done())
	<-ctx.Done()
	factory.Shutdown()
}

func established(crd *unstructured.Unstructured) bool {
	conditions, _, _ := unstructured.NestedSlice(crd.Object, "status", "conditions")
	for _, raw := range conditions {
		condition, ok := raw.(map[string]interface{})
		if ok && condition["type"] == "Established" && condition["status"] == "True" {
			return true
		}
	}
	return false
}
func (s *Store) SyncStatus() (bool, map[string]bool, map[string]string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	states := map[string]bool{}
	warnings := map[string]string{}
	ready := s.expectedInformers > 0
	requiredInformers := 0
	for k, inf := range s.informers {
		states[k] = inf.HasSynced()
		if !s.optionalInformers[k] {
			requiredInformers++
			ready = ready && states[k]
		}
	}
	ready = ready && requiredInformers == s.expectedInformers
	for k, v := range s.watchErrors {
		warnings[k] = v
	}
	return ready, states, warnings
}

// Get returns an isolated snapshot without copying unrelated resources.
func (s *Store) Get(kind, namespace, name string) (*unstructured.Unstructured, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.objects[ID(kind, namespace, name)]
	if !ok {
		return nil, false
	}
	return u.DeepCopy(), true
}
func (s *Store) Objects() []*unstructured.Unstructured {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*unstructured.Unstructured, 0, len(s.objects))
	for _, u := range s.objects {
		out = append(out, u.DeepCopy())
	}
	sort.Slice(out, func(i, j int) bool {
		return ID(out[i].GetKind(), out[i].GetNamespace(), out[i].GetName()) < ID(out[j].GetKind(), out[j].GetNamespace(), out[j].GetName())
	})
	return out
}
func Text(u *unstructured.Unstructured, fields ...string) string {
	v, _, _ := unstructured.NestedString(u.Object, fields...)
	return v
}

func eventObjectPath(u *unstructured.Unstructured) []string {
	if _, found, _ := unstructured.NestedMap(u.Object, "regarding"); found {
		return []string{"regarding"}
	}
	return []string{"involvedObject"}
}

func Number(u *unstructured.Unstructured, fields ...string) int64 {
	v, _, _ := unstructured.NestedInt64(u.Object, fields...)
	return v
}
func Summary(u *unstructured.Unstructured) inventory.Resource {
	r := inventory.Resource{ID: ID(u.GetKind(), u.GetNamespace(), u.GetName()), Kind: u.GetKind(), Namespace: u.GetNamespace(), Name: u.GetName(), Version: u.GetResourceVersion(), Created: u.GetCreationTimestamp().Time.UTC().Format(time.RFC3339), Status: "Unknown", Conditions: []inventory.Condition{}, Containers: []inventory.Container{}}
	conditions, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, c := range conditions {
		if m, ok := c.(map[string]interface{}); ok {
			r.Conditions = append(r.Conditions, inventory.Condition{Type: stringValue(m["type"]), Status: stringValue(m["status"]), Reason: stringValue(m["reason"])})
		}
	}
	switch u.GetKind() {
	case "Pod":
		r.Status = Text(u, "status", "phase")
		statuses, _, _ := unstructured.NestedSlice(u.Object, "status", "containerStatuses")
		for _, v := range statuses {
			m, _ := v.(map[string]interface{})
			state, _ := m["state"].(map[string]interface{})
			for _, k := range []string{"waiting", "terminated"} {
				if x, ok := state[k].(map[string]interface{}); ok && stringValue(x["reason"]) != "" && stringValue(x["reason"]) != "Completed" {
					r.Status = stringValue(x["reason"])
				}
			}
		}
		if r.Status == "Running" {
			r.Status = "NotReady"
			for _, c := range r.Conditions {
				if c.Type == "Ready" && c.Status == "True" {
					r.Status = "Ready"
				}
			}
		}
	case "Node":
		r.Status = "NotReady"
		for _, c := range r.Conditions {
			if c.Type == "Ready" && c.Status == "True" {
				r.Status = "Ready"
			}
		}
	case "Deployment", "StatefulSet", "ReplicaSet":
		desired := int64(1)
		if n, ok, _ := unstructured.NestedInt64(u.Object, "spec", "replicas"); ok {
			desired = n
		}
		r.Status = fmt.Sprintf("%d/%d ready", Number(u, "status", "readyReplicas"), desired)
		if Number(u, "status", "observedGeneration") < u.GetGeneration() {
			r.Status = "Reconciling"
		}
	case "DaemonSet":
		r.Status = fmt.Sprintf("%d/%d ready", Number(u, "status", "numberReady"), Number(u, "status", "desiredNumberScheduled"))
	case "Job":
		r.Status = "Active"
		for _, c := range r.Conditions {
			if c.Status == "True" && (c.Type == "Complete" || c.Type == "Failed") {
				r.Status = c.Type
			}
		}
	case "Namespace":
		r.Status = Text(u, "status", "phase")
	case "PodDisruptionBudget":
		if _, found, _ := unstructured.NestedInt64(u.Object, "status", "expectedPods"); found {
			r.Status = fmt.Sprintf("%d/%d healthy · %d disruptions allowed", Number(u, "status", "currentHealthy"), Number(u, "status", "desiredHealthy"), Number(u, "status", "disruptionsAllowed"))
		} else {
			r.Status = "Reconciling"
		}
	case "LimitRange":
		r.Status = "Configured"
	case "ResourceQuota":
		r.Status = "Configured"
	case "CronJob":
		r.Status = "Scheduled"
		if b, _, _ := unstructured.NestedBool(u.Object, "spec", "suspend"); b {
			r.Status = "Suspended"
		}
	case "PersistentVolumeClaim":
		r.Status = Text(u, "status", "phase")
		if r.Status == "" {
			r.Status = "Pending"
		}
	case "PersistentVolume":
		r.Status = Text(u, "status", "phase")
		if r.Status == "" {
			r.Status = "Unknown"
		}
	case "StorageClass":
		r.Status = Text(u, "provisioner")
		if r.Status == "" {
			r.Status = "Configured"
		}
	case "VolumeAttachment":
		attached, found, _ := unstructured.NestedBool(u.Object, "status", "attached")
		switch {
		case !found:
			r.Status = "Attaching"
		case attached:
			r.Status = "Attached"
		default:
			r.Status = "Detached"
		}
	case "CustomResourceDefinition":
		r.Status = "NotEstablished"
		conditions, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
		for _, raw := range conditions {
			condition, ok := raw.(map[string]interface{})
			if ok && condition["type"] == "Established" && condition["status"] == "True" {
				r.Status = "Established"
			}
			if ok && condition["type"] == "Terminating" && condition["status"] == "True" {
				r.Status = "Terminating"
			}
		}
	case "Certificate":
		r.Status = "Unknown"
		for _, condition := range r.Conditions {
			if condition.Type == "Ready" {
				r.Status = condition.Status
			}
		}
	default:
		r.Status = "Observed"
	}
	path := []string{"spec", "template", "spec", "containers"}
	if u.GetKind() == "Pod" {
		path = []string{"spec", "containers"}
	}
	if u.GetKind() == "CronJob" {
		path = []string{"spec", "jobTemplate", "spec", "template", "spec", "containers"}
	}
	cs, _, _ := unstructured.NestedSlice(u.Object, path...)
	for _, v := range cs {
		m, _ := v.(map[string]interface{})
		r.Containers = append(r.Containers, inventory.Container{Name: stringValue(m["name"]), Image: stringValue(m["image"])})
	}
	r.Revision = u.GetAnnotations()["deployment.kubernetes.io/revision"]
	return r
}
func stringValue(v interface{}) string { s, _ := v.(string); return s }
func Events(objects []*unstructured.Unstructured, ns, uid string) []inventory.Event {
	out := []inventory.Event{}
	for _, u := range objects {
		path := eventObjectPath(u)
		targetNS := Text(u, append(path, "namespace")...)
		if targetNS == "" {
			targetNS = u.GetNamespace()
		}
		targetUID := Text(u, append(path, "uid")...)
		if u.GetKind() != "Event" || (ns != "" && u.GetNamespace() != ns) || (uid != "" && targetUID != uid) {
			continue
		}
		msg := Text(u, "message")
		if msg == "" {
			msg = Text(u, "note")
		}
		// Event text is untrusted free text and may contain credentials.
		msg = sanitize.Text(msg)
		if len(msg) > 2048 {
			msg = msg[:2048]
		}
		// First and latest observations have different semantics. Compare all
		// available API generations rather than letting eventTime hide repeats.
		first, at := eventTimes(u)
		count, found, _ := unstructured.NestedInt64(u.Object, "series", "count")
		if !found || count < 1 {
			count, found, _ = unstructured.NestedInt64(u.Object, "count")
		}
		if !found || count < 1 {
			count, found, _ = unstructured.NestedInt64(u.Object, "deprecatedCount")
		}
		if !found || count < 1 {
			count = 1
		}
		out = append(out, inventory.Event{ID: string(u.GetUID()), Namespace: targetNS, ResourceID: ID(Text(u, append(path, "kind")...), targetNS, Text(u, append(path, "name")...)), Type: Text(u, "type"), Reason: Text(u, "reason"), Message: msg, Time: at, FirstSeen: first, Count: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	if len(out) > 100 {
		out = out[:100]
	}
	return out
}

// eventTimes normalizes both core/v1 and events.k8s.io timestamp fields.
func eventTimes(u *unstructured.Unstructured) (string, string) {
	var first, latest time.Time
	for _, path := range [][]string{{"eventTime"}, {"firstTimestamp"}, {"deprecatedFirstTimestamp"}, {"lastTimestamp"}, {"deprecatedLastTimestamp"}, {"series", "lastObservedTime"}} {
		at, err := time.Parse(time.RFC3339Nano, Text(u, path...))
		if err != nil || at.IsZero() {
			continue
		}
		if first.IsZero() || at.Before(first) {
			first = at
		}
		if latest.IsZero() || at.After(latest) {
			latest = at
		}
	}
	if first.IsZero() {
		first = u.GetCreationTimestamp().Time
		latest = first
	}
	return first.UTC().Format(time.RFC3339Nano), latest.UTC().Format(time.RFC3339Nano)
}
