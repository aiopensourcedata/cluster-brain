package scenarios

import (
	"context"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

type state struct {
	deployment *appsv1.Deployment
	pods       *corev1.PodList
	sets       *appsv1.ReplicaSetList
	services   *corev1.ServiceList
	events     *corev1.EventList
	slices     *discoveryv1.EndpointSliceList
}

func readState(ctx context.Context, client kubernetes.Interface, ns string) (state, error) {
	s := state{}
	var err error
	s.deployment, err = client.AppsV1().Deployments(ns).Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		return s, err
	}
	selected := metav1.ListOptions{LabelSelector: appLabel + "=" + appName, Limit: 100}
	s.pods, err = client.CoreV1().Pods(ns).List(ctx, selected)
	if err != nil {
		return s, err
	}
	s.sets, err = client.AppsV1().ReplicaSets(ns).List(ctx, selected)
	if err != nil {
		return s, err
	}
	s.services, err = client.CoreV1().Services(ns).List(ctx, selected)
	if err != nil {
		return s, err
	}
	s.events, err = client.CoreV1().Events(ns).List(ctx, metav1.ListOptions{Limit: 100})
	if err != nil {
		return s, err
	}
	s.slices, err = client.DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{LabelSelector: "kubernetes.io/service-name=" + appName, Limit: 100})
	if err != nil {
		return s, err
	}
	for _, list := range []metav1.ListInterface{s.pods, s.sets, s.services, s.events, s.slices} {
		if list.GetContinue() != "" {
			return s, errIncomplete
		}
	}
	if len(s.pods.Items) > 100 || len(s.sets.Items) > 100 || len(s.services.Items) > 100 || len(s.events.Items) > 100 || len(s.slices.Items) > 100 {
		return s, errIncomplete
	}
	return s, nil
}

func (s state) matches(uid, image, expectation, runID string) bool {
	d := s.deployment
	if string(d.UID) != uid || d.Status.ObservedGeneration < d.Generation || d.Status.UpdatedReplicas != 1 {
		return false
	}
	active := []corev1.Pod{}
	for _, p := range s.pods.Items {
		if p.DeletionTimestamp == nil {
			active = append(active, p)
		}
	}
	if len(active) != 1 || len(active[0].Spec.Containers) != 1 || active[0].Spec.Containers[0].Image != image {
		return false
	}
	p := active[0]
	owned := false
	for _, set := range s.sets.Items {
		parent := false
		for _, owner := range set.OwnerReferences {
			parent = parent || string(owner.UID) == uid && owner.Kind == "Deployment"
		}
		for _, owner := range p.OwnerReferences {
			owned = owned || parent && owner.UID == set.UID && owner.Kind == "ReplicaSet"
		}
	}
	if !owned {
		return false
	}
	ready, scheduled := false, false
	for _, condition := range p.Status.Conditions {
		ready = ready || condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue
		scheduled = scheduled || condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse && condition.Reason == "Unschedulable"
	}
	switch expectation {
	case "healthy":
		if !ready || d.Status.ReadyReplicas != 1 || d.Status.AvailableReplicas != 1 || len(p.Status.ContainerStatuses) != 1 || p.Status.ContainerStatuses[0].ImageID == "" {
			return false
		}
		serviceExists := false
		for _, service := range s.services.Items {
			serviceExists = serviceExists || service.Name == appName && service.Spec.Selector[appLabel] == appName
		}
		if !serviceExists {
			return false
		}
		for _, slice := range s.slices.Items {
			for _, endpoint := range slice.Endpoints {
				if endpoint.TargetRef != nil && endpoint.TargetRef.UID == p.UID && endpoint.Conditions.Ready != nil && *endpoint.Conditions.Ready && len(endpoint.Addresses) > 0 {
					return true
				}
			}
		}
	case "readiness_failed":
		if ready || p.Status.Phase != corev1.PodRunning || d.Status.ReadyReplicas != 0 || len(p.Status.ContainerStatuses) != 1 || p.Status.ContainerStatuses[0].State.Running == nil || p.Status.ContainerStatuses[0].RestartCount != 0 || p.Spec.Containers[0].ReadinessProbe == nil || p.Spec.Containers[0].ReadinessProbe.HTTPGet == nil || p.Spec.Containers[0].ReadinessProbe.HTTPGet.Path != "/absent" {
			return false
		}
		for _, e := range s.events.Items {
			if e.InvolvedObject.UID == p.UID && e.Reason == "Unhealthy" && strings.Contains(e.Message, "404") {
				return true
			}
		}
	case "unschedulable":
		if ready || p.Status.Phase != corev1.PodPending || !scheduled || p.Spec.NodeSelector["cluster-brain.io/slot"] != runID {
			return false
		}
		for _, e := range s.events.Items {
			if e.InvolvedObject.UID == p.UID && e.Reason == "FailedScheduling" {
				return true
			}
		}
	}
	return false
}
func (s state) imageID() string {
	for _, p := range s.pods.Items {
		if p.DeletionTimestamp == nil && len(p.Status.ContainerStatuses) == 1 {
			return p.Status.ContainerStatuses[0].ImageID
		}
	}
	return ""
}

func (r *Runner) wait(ctx context.Context, client kubernetes.Interface, ns, uid, image, expectation, runID string) (state, error) {
	interval := r.PollInterval
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	stable := 0
	for {
		if err := ctx.Err(); err != nil {
			return state{}, err
		}
		s, err := readState(ctx, client, ns)
		if err != nil && !apierrors.IsNotFound(err) {
			return s, err
		}
		if err == nil && string(s.deployment.UID) != uid {
			return s, errIdentity
		}
		if err == nil && s.matches(uid, image, expectation, runID) {
			stable++
		} else {
			stable = 0
		}
		if stable >= 2 {
			return s, nil
		}
		select {
		case <-ctx.Done():
			return s, ctx.Err()
		case <-ticker.C:
		}
	}
}
