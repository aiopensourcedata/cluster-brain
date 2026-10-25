package scenarios

import (
	"context"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
)

func workload(ns, image string) *appsv1.Deployment {
	labels := map[string]string{appLabel: appName}
	probe := func(path string) *corev1.Probe {
		return &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: path, Port: intstr.FromInt32(8080)}}, PeriodSeconds: 2, TimeoutSeconds: 1, FailureThreshold: 1}
	}
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: appName, Namespace: ns, Labels: labels}, Spec: appsv1.DeploymentSpec{
		Replicas: ptr.To(int32(1)), RevisionHistoryLimit: ptr.To(int32(2)), Selector: &metav1.LabelSelector{MatchLabels: labels}, Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
		Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: corev1.PodSpec{
			AutomountServiceAccountToken: ptr.To(false), TerminationGracePeriodSeconds: ptr.To(int64(5)),
			SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: ptr.To(true), RunAsUser: ptr.To(int64(65532)), RunAsGroup: ptr.To(int64(65532)), SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
			Containers:      []corev1.Container{{Name: appName, Image: image, ImagePullPolicy: corev1.PullIfNotPresent, Ports: []corev1.ContainerPort{{ContainerPort: 8080}}, ReadinessProbe: probe("/ready"), LivenessProbe: probe("/live"), Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("16Mi")}, Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("32Mi")}}, SecurityContext: &corev1.SecurityContext{AllowPrivilegeEscalation: ptr.To(false), ReadOnlyRootFilesystem: ptr.To(true), Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}}}},
		}},
	}}
}

func (r *Runner) createReader(ctx context.Context, ns string) error {
	_, err := r.Admin.CoreV1().ServiceAccounts(ns).Create(ctx, &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "observer", Namespace: ns}, AutomountServiceAccountToken: ptr.To(false)}, metav1.CreateOptions{})
	if err != nil {
		return err
	}
	_, err = r.Admin.RbacV1().Roles(ns).Create(ctx, &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "observer", Namespace: ns}, Rules: []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{"pods", "services", "events"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"apps"}, Resources: []string{"deployments", "replicasets"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{"discovery.k8s.io"}, Resources: []string{"endpointslices"}, Verbs: []string{"get", "list"}},
	}}, metav1.CreateOptions{})
	if err != nil {
		return err
	}
	_, err = r.Admin.RbacV1().RoleBindings(ns).Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "observer", Namespace: ns}, RoleRef: rbacv1.RoleRef{APIGroup: "rbac.authorization.k8s.io", Kind: "Role", Name: "observer"}, Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Name: "observer", Namespace: ns}}}, metav1.CreateOptions{})
	return err
}

func (r *Runner) createWorkload(ctx context.Context, ns, image string, pullNever bool) (string, error) {
	object := workload(ns, image)
	if pullNever {
		object.Spec.Template.Spec.Containers[0].ImagePullPolicy = corev1.PullNever
	}
	d, err := r.Admin.AppsV1().Deployments(ns).Create(ctx, object, metav1.CreateOptions{})
	if err != nil {
		return "", err
	}
	_, err = r.Admin.CoreV1().Services(ns).Create(ctx, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: appName, Namespace: ns, Labels: map[string]string{appLabel: appName}}, Spec: corev1.ServiceSpec{Selector: map[string]string{appLabel: appName}, Ports: []corev1.ServicePort{{Port: 8080, TargetPort: intstr.FromInt32(8080)}}}}, metav1.CreateOptions{})
	return string(d.UID), err
}

// Only the created deployment can be changed, and every transition rechecks UID.
func (r *Runner) transition(ctx context.Context, ns string, uid string, expectation, runID string) error {
	d, err := r.Admin.AppsV1().Deployments(ns).Get(ctx, appName, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if string(d.UID) != uid {
		return errIdentity
	}
	if len(d.Spec.Template.Spec.Containers) != 1 || d.Spec.Template.Spec.Containers[0].ReadinessProbe == nil || d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet == nil {
		return errUnexpected
	}
	d.Spec.Template.Spec.NodeSelector = nil
	d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/ready"
	if expectation == "readiness_failed" {
		d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/absent"
	}
	if expectation == "unschedulable" {
		selector := "cluster-brain.io/slot=" + runID
		nodes, err := r.Admin.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: selector, Limit: 1})
		if err != nil {
			return err
		}
		if len(nodes.Items) != 0 {
			return errUnexpected
		}
		d.Spec.Template.Spec.NodeSelector = map[string]string{"cluster-brain.io/slot": runID}
	}
	_, err = r.Admin.AppsV1().Deployments(ns).Update(ctx, d, metav1.UpdateOptions{})
	return err
}
