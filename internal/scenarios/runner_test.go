package scenarios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	appsv1 "k8s.io/api/apps/v1"
	authzv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"
)

// A controlled client simulates controller outputs. These tests verify lifecycle
// and evidence handling, not real scheduler, kubelet, or garbage-collector behavior.
func controlledRunner(t *testing.T) (*Runner, *fake.Clientset) {
	t.Helper()
	admin := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "keep", UID: "unrelated"}})
	admin.PrependReactor("create", "*", func(action ktesting.Action) (bool, runtime.Object, error) {
		object := action.(ktesting.CreateAction).GetObject()
		if meta, ok := object.(metav1.Object); ok {
			if meta.GetUID() == "" {
				meta.SetUID(types.UID(action.GetResource().Resource + "-" + meta.GetName()))
			}
			meta.SetResourceVersion("1")
		}
		return false, nil, nil
	})
	// The specific deployment reactor runs ahead of generic create metadata.
	controller := func(action ktesting.Action) (bool, runtime.Object, error) {
		var d *appsv1.Deployment
		if action.GetVerb() == "create" {
			d = action.(ktesting.CreateAction).GetObject().(*appsv1.Deployment)
			d.UID = "workload"
			d.Generation = 1
		} else {
			d = action.(ktesting.UpdateAction).GetObject().(*appsv1.Deployment)
			d.Generation++
		}
		d.ResourceVersion = fmt.Sprint(d.Generation)
		// Test that raw specification values do not enter exported evidence.
		d.Spec.Template.Spec.Containers[0].Env = []corev1.EnvVar{{Name: "PRIVATE", Value: "RAW-SPEC-SENTINEL"}}
		simulate(t, admin, d)
		return false, nil, nil
	}
	admin.PrependReactor("create", "deployments", controller)
	admin.PrependReactor("update", "deployments", controller)
	r := &Runner{Admin: admin, PollInterval: time.Millisecond}
	r.Reader = func(ctx context.Context, ns string) (kubernetes.Interface, error) {
		reader := fake.NewSimpleClientset()
		reader.PrependReactor("*", "*", func(action ktesting.Action) (bool, runtime.Object, error) {
			if action.GetResource().Resource == "selfsubjectaccessreviews" {
				review := action.(ktesting.CreateAction).GetObject().(*authzv1.SelfSubjectAccessReview)
				a := review.Spec.ResourceAttributes
				allowed := a.Namespace == ns && (a.Verb == "get" || a.Verb == "list") && a.Resource != "secrets" && a.Subresource == ""
				return true, &authzv1.SelfSubjectAccessReview{Status: authzv1.SubjectAccessReviewStatus{Allowed: allowed}}, nil
			}
			if action.GetNamespace() != ns || action.GetVerb() != "get" && action.GetVerb() != "list" {
				return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: action.GetResource().Resource}, "", errors.New("observer denied"))
			}
			return ktesting.ObjectReaction(admin.Tracker())(action)
		})
		return reader, nil
	}
	return r, admin
}

func simulate(t *testing.T, client *fake.Clientset, d *appsv1.Deployment) {
	t.Helper()
	ns := d.Namespace
	for _, resource := range []schema.GroupVersionResource{{Version: "v1", Resource: "pods"}, {Group: "apps", Version: "v1", Resource: "replicasets"}, {Version: "v1", Resource: "events"}, {Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}} {
		kind := map[string]string{"pods": "Pod", "replicasets": "ReplicaSet", "events": "Event", "endpointslices": "EndpointSlice"}[resource.Resource]
		list, err := client.Tracker().List(resource, schema.GroupVersionKind{Group: resource.Group, Version: resource.Version, Kind: kind}, ns)
		if err != nil {
			t.Fatal(err)
		}
		objects, err := runtime.DefaultUnstructuredConverter.ToUnstructured(list)
		if err != nil {
			t.Fatal(err)
		}
		items, _ := objects["items"].([]any)
		for _, raw := range items {
			name := raw.(map[string]any)["metadata"].(map[string]any)["name"].(string)
			if err := client.Tracker().Delete(resource, ns, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	labels := map[string]string{appLabel: appName}
	rsUID, podUID := types.UID(fmt.Sprintf("rs-%d", d.Generation)), types.UID(fmt.Sprintf("pod-%d", d.Generation))
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "app-rs", Namespace: ns, UID: rsUID, ResourceVersion: fmt.Sprint(d.Generation), Labels: labels, OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: appName, UID: d.UID, APIVersion: "apps/v1"}}}, Spec: appsv1.ReplicaSetSpec{Replicas: ptr.To(int32(1))}}
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "app-pod", Namespace: ns, UID: podUID, ResourceVersion: fmt.Sprint(d.Generation), Labels: labels, OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: rs.Name, UID: rsUID, APIVersion: "apps/v1"}}}, Spec: *d.Spec.Template.Spec.DeepCopy(), Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}, ContainerStatuses: []corev1.ContainerStatus{{Name: appName, ImageID: "containerd://sha256:fixture-image", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}}}
	ready := true
	var event *corev1.Event
	if d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path == "/absent" {
		ready = false
		p.Status.Conditions[0].Status = corev1.ConditionFalse
		p.Status.ContainerStatuses[0].Ready = false
		event = &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "probe-event", Namespace: ns, UID: "probe-event", ResourceVersion: "1"}, InvolvedObject: corev1.ObjectReference{Kind: "Pod", Namespace: ns, Name: p.Name, UID: podUID}, Type: "Warning", Reason: "Unhealthy", Message: "Readiness probe failed: HTTP status 404"}
	}
	if len(d.Spec.Template.Spec.NodeSelector) > 0 {
		ready = false
		p.Status.Phase = corev1.PodPending
		p.Status.ContainerStatuses = nil
		p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable"}}
		event = &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "scheduler-event", Namespace: ns, UID: "scheduler-event", ResourceVersion: "1"}, InvolvedObject: corev1.ObjectReference{Kind: "Pod", Namespace: ns, Name: p.Name, UID: podUID}, Type: "Warning", Reason: "FailedScheduling", Message: "No nodes match node selector"}
	}
	d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1}
	if ready {
		d.Status.ReadyReplicas, d.Status.AvailableReplicas = 1, 1
	}
	slice := &discoveryv1.EndpointSlice{ObjectMeta: metav1.ObjectMeta{Name: "app-endpoints", Namespace: ns, UID: "slice", ResourceVersion: fmt.Sprint(d.Generation), Labels: map[string]string{"kubernetes.io/service-name": appName}}, AddressType: discoveryv1.AddressTypeIPv4, Endpoints: []discoveryv1.Endpoint{{Addresses: []string{"10.0.0.1"}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Namespace: ns, Name: p.Name, UID: podUID}, Conditions: discoveryv1.EndpointConditions{Ready: &ready}}}}
	for _, entry := range []struct {
		gvr schema.GroupVersionResource
		obj runtime.Object
	}{{schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}, rs}, {schema.GroupVersionResource{Version: "v1", Resource: "pods"}, p}, {schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}, slice}} {
		if err := client.Tracker().Create(entry.gvr, entry.obj, ns); err != nil {
			t.Fatal(err)
		}
	}
	if event != nil {
		if err := client.Tracker().Create(schema.GroupVersionResource{Version: "v1", Resource: "events"}, event, ns); err != nil {
			t.Fatal(err)
		}
	}
}

func options(t *testing.T) Options {
	// Leave scheduling headroom under the race detector and concurrent package
	// tests. Failure tests still exercise this bounded per-phase deadline.
	return Options{Context: "kind-cluster-brain-tests", Image: "cluster-brain-scenario-app:test", Output: filepath.Join(t.TempDir(), "run"), AllowMutations: true, PhaseTimeout: 5 * time.Second}
}

func TestControlledLifecycleCapturesVerifiedPhasesAndCleansOnlyOwnedNamespace(t *testing.T) {
	r, client := controlledRunner(t)
	o := options(t)
	report, err := r.Run(context.Background(), o)
	if err != nil || report.Outcome != "complete" || report.Cleanup != "deleted" || len(report.Phases) != 5 {
		t.Fatal(report, err)
	}
	for _, phase := range report.Phases {
		if !phase.Verified || phase.Bundle == "" {
			t.Fatal(phase)
		}
		raw, err := os.ReadFile(filepath.Join(o.Output, phase.Bundle))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "RAW-SPEC-SENTINEL") || strings.Contains(string(raw), "controller.json") {
			t.Fatal("private controller/spec data was exported")
		}
		b, err := evidence.Decode(strings.NewReader(string(raw)))
		if err != nil || b.Run.Mode != "evidence-only" || b.Answer != "" || len(b.Evidence) == 0 {
			t.Fatal(b, err)
		}
		sawPod, sawFaultEvent := false, false
		for _, entry := range b.Evidence {
			if entry.Target.Kind != "Pod" {
				continue
			}
			sawPod = sawPod || entry.Tool == "resource_status"
			if entry.Tool == "events" {
				sawFaultEvent = sawFaultEvent || phase.Expectation == "readiness_failed" && strings.Contains(string(entry.Data), "Unhealthy") || phase.Expectation == "unschedulable" && strings.Contains(string(entry.Data), "FailedScheduling")
			}
		}
		if !sawPod || phase.Expectation != "healthy" && !sawFaultEvent {
			t.Fatal("verified phase did not export its Pod/event signal", phase, b.Evidence)
		}
		info, _ := os.Stat(filepath.Join(o.Output, phase.Bundle))
		if info.Mode().Perm() != 0600 {
			t.Fatal("artifact not private")
		}
	}
	if _, err := client.CoreV1().Namespaces().Get(context.Background(), "keep", metav1.GetOptions{}); err != nil {
		t.Fatal("unrelated namespace was touched")
	}
	info, _ := os.Stat(o.Output)
	if info.Mode().Perm() != 0700 {
		t.Fatal("output directory not private")
	}
	for _, action := range client.Actions() {
		if action.GetVerb() == "delete" && action.GetResource().Resource == "namespaces" {
			deletion := action.(ktesting.DeleteAction)
			if deletion.GetName() != report.Namespace || deletion.GetDeleteOptions().Preconditions == nil || *deletion.GetDeleteOptions().Preconditions.UID != report.NamespaceUID {
				t.Fatal("unsafe namespace deletion", deletion)
			}
		}
	}
}

func TestFailureAndCancellationKeepResultsAndCleanup(t *testing.T) {
	for _, mode := range []string{"forbidden", "cancelled", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			r, client := controlledRunner(t)
			o := options(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client.PrependReactor("update", "deployments", func(action ktesting.Action) (bool, runtime.Object, error) {
				if mode == "timeout" {
					d := action.(ktesting.UpdateAction).GetObject().(*appsv1.Deployment)
					d.Generation++
					if err := client.Tracker().Update(action.GetResource(), d, d.Namespace); err != nil {
						t.Fatal(err)
					}
					return true, d, nil
				}
				if mode == "cancelled" {
					cancel()
					return true, nil, context.Canceled
				}
				return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "deployments"}, appName, errors.New("PRIVATE-ERROR-SENTINEL"))
			})
			report, err := r.Run(ctx, o)
			if err == nil || report.Outcome != "failed" || report.Cleanup != "deleted" || len(report.Phases) != 2 || !report.Phases[0].Verified || report.Phases[1].Verified || report.ErrorCode != mode {
				t.Fatal(report, err)
			}
			raw, _ := os.ReadFile(filepath.Join(o.Output, "report.json"))
			if strings.Contains(string(raw), "PRIVATE-ERROR-SENTINEL") {
				t.Fatal("raw API error persisted")
			}
		})
	}
}

func TestCleanupRefusesChangedOwnershipAndUID(t *testing.T) {
	for _, changeUID := range []bool{false, true} {
		r, client := controlledRunner(t)
		object := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "cb-check-owned", UID: "old", Labels: map[string]string{ownerLabel: "run"}}}
		if changeUID {
			object.UID = "replacement"
		} else {
			object.Labels[ownerLabel] = "another"
		}
		if _, err := client.CoreV1().Namespaces().Create(context.Background(), object, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := r.cleanup(context.Background(), object.Name, "old", "run"); !errors.Is(err, errIdentity) {
			t.Fatal(err)
		}
		for _, a := range client.Actions() {
			if a.GetVerb() == "delete" {
				t.Fatal("deleted a namespace with changed identity")
			}
		}
	}
}

func TestCleanupRechecksIdentityAfterResourceVersionConflict(t *testing.T) {
	r, client := controlledRunner(t)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "cb-check-owned", UID: "owned", ResourceVersion: "1", Labels: map[string]string{ownerLabel: "run"}}}
	if _, err := client.CoreV1().Namespaces().Create(context.Background(), ns, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	client.PrependReactor("delete", "namespaces", func(action ktesting.Action) (bool, runtime.Object, error) {
		attempts++
		if attempts == 1 {
			ns.ResourceVersion = "2"
			if err := client.Tracker().Update(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}, ns, ""); err != nil {
				t.Fatal(err)
			}
			return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "namespaces"}, ns.Name, errors.New("changed"))
		}
		options := action.(ktesting.DeleteAction).GetDeleteOptions()
		if options.Preconditions == nil || *options.Preconditions.UID != "owned" || *options.Preconditions.ResourceVersion != "2" {
			t.Fatal("retry dropped identity/version guards")
		}
		return false, nil, nil
	})
	if err := r.cleanup(context.Background(), ns.Name, "owned", "run"); err != nil || attempts != 2 {
		t.Fatal(err, attempts)
	}
}

func TestOptionsAndOutputRefuseUnsafeRunsBeforeMutation(t *testing.T) {
	for _, change := range []func(*Options){func(o *Options) { o.AllowMutations = false }, func(o *Options) { o.Context = "kind-boutique" }, func(o *Options) { o.Context = "production" }, func(o *Options) { o.Image = "app:latest" }, func(o *Options) { o.Image = "app" }, func(o *Options) { o.PhaseTimeout = 0 }} {
		r, client := controlledRunner(t)
		o := options(t)
		change(&o)
		if _, err := r.Run(context.Background(), o); err == nil || len(client.Actions()) != 0 {
			t.Fatal("unsafe run was started")
		}
	}
	r, client := controlledRunner(t)
	o := options(t)
	if err := os.Mkdir(o.Output, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(context.Background(), o); err == nil || len(client.Actions()) != 0 {
		t.Fatal("existing output was reused")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, client = controlledRunner(t)
	if _, err := r.Run(ctx, options(t)); !errors.Is(err, context.Canceled) || len(client.Actions()) != 0 {
		t.Fatal("canceled run mutated Kubernetes", err)
	}
}

func TestObserverWithUnexpectedPermissionsStopsBeforeWorkloadCreation(t *testing.T) {
	r, client := controlledRunner(t)
	r.Reader = func(context.Context, string) (kubernetes.Interface, error) {
		reader := fake.NewSimpleClientset()
		reader.PrependReactor("create", "selfsubjectaccessreviews", func(ktesting.Action) (bool, runtime.Object, error) {
			return true, &authzv1.SelfSubjectAccessReview{Status: authzv1.SubjectAccessReviewStatus{Allowed: true}}, nil
		})
		return reader, nil
	}
	report, err := r.Run(context.Background(), options(t))
	if err == nil || report.Cleanup != "deleted" || len(report.Phases) != 0 || report.ErrorCode != "unexpected_state_or_permissions" {
		t.Fatal(report, err)
	}
	for _, action := range client.Actions() {
		if action.GetResource().Resource == "deployments" {
			t.Fatal("created workload despite observer permission mismatch")
		}
	}
}

func TestArtifactCollisionIsNotOverwrittenOrReportedAsSuccess(t *testing.T) {
	r, _ := controlledRunner(t)
	o := options(t)
	original := r.Reader
	r.Reader = func(ctx context.Context, ns string) (kubernetes.Interface, error) {
		if err := os.WriteFile(filepath.Join(o.Output, "report.json"), []byte("preserve"), 0600); err != nil {
			t.Fatal(err)
		}
		return original(ctx, ns)
	}
	report, err := r.Run(context.Background(), o)
	if err == nil || report.Outcome != "failed" || report.Cleanup != "deleted" || report.ErrorCode != "artifact_write_failed" {
		t.Fatal(report, err)
	}
	raw, _ := os.ReadFile(filepath.Join(o.Output, "report.json"))
	if string(raw) != "preserve" {
		t.Fatal("overwrote existing artifact")
	}
}

func TestStateRequiresCorrectEventsAndEndpointUID(t *testing.T) {
	_, client := controlledRunner(t)
	ns := "check"
	d := workload(ns, "app:test")
	d.UID = "owner"
	d.Generation = 1
	if _, err := client.AppsV1().Deployments(ns).Create(context.Background(), d, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CoreV1().Services(ns).Create(context.Background(), &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: appName, Namespace: ns, Labels: map[string]string{appLabel: appName}}, Spec: corev1.ServiceSpec{Selector: map[string]string{appLabel: appName}, Ports: []corev1.ServicePort{{Port: 8080}}}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	uid := "workload"
	s, err := readState(context.Background(), client, ns)
	if err != nil {
		t.Fatal(err)
	}
	if !s.matches(uid, "app:test", "healthy", "run") {
		t.Fatal("healthy fixture did not match")
	}
	s.slices.Items[0].Endpoints[0].TargetRef.UID = "different"
	if s.matches(uid, "app:test", "healthy", "run") {
		t.Fatal("wrong endpoint identity accepted")
	}
	for _, expected := range []string{"readiness_failed", "unschedulable"} {
		d, _ = client.AppsV1().Deployments(ns).Get(context.Background(), appName, metav1.GetOptions{})
		d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/ready"
		d.Spec.Template.Spec.NodeSelector = nil
		if expected == "readiness_failed" {
			d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/absent"
		} else {
			d.Spec.Template.Spec.NodeSelector = map[string]string{"cluster-brain.io/slot": "run"}
		}
		if _, err := client.AppsV1().Deployments(ns).Update(context.Background(), d, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
		s, _ := readState(context.Background(), client, ns)
		if !s.matches(uid, "app:test", expected, "run") {
			t.Fatal("fault did not match", expected)
		}
		s.events.Items[0].InvolvedObject.UID = "different"
		if s.matches(uid, "app:test", expected, "run") {
			t.Fatal("unrelated event verified fault")
		}
	}
}
