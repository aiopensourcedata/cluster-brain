package metrics

import (
	"errors"
	"math"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	podresources "k8s.io/component-helpers/resource"
)

func quantities(values map[string]string) (Resources, error) {
	out := Resources{}
	if raw, ok := values["cpu"]; ok {
		q, err := resource.ParseQuantity(raw)
		if err != nil || q.Sign() < 0 {
			return out, errors.New("invalid CPU quantity")
		}
		value := q.AsApproximateFloat64() * 1000
		if math.IsInf(value, 0) || math.IsNaN(value) {
			return out, errors.New("invalid CPU quantity")
		}
		out.CPUMilliCores = &value
	}
	if raw, ok := values["memory"]; ok {
		q, err := resource.ParseQuantity(raw)
		if err != nil || q.Sign() < 0 || q.AsApproximateFloat64() >= float64(math.MaxInt64) {
			return out, errors.New("invalid memory quantity")
		}
		value := q.Value()
		out.MemoryBytes = &value
	}
	return out, nil
}
func decode(u *unstructured.Unstructured, kind string) (Sample, error) {
	invalid := errors.New("invalid metrics sample")
	at, err := time.Parse(time.RFC3339Nano, cluster.Text(u, "timestamp"))
	if err != nil {
		return Sample{}, invalid
	}
	window, err := time.ParseDuration(cluster.Text(u, "window"))
	if err != nil || window <= 0 {
		return Sample{}, invalid
	}
	if u.GetName() == "" || kind == "Pod" && u.GetNamespace() == "" {
		return Sample{}, invalid
	}
	s := Sample{ID: cluster.ID(kind, u.GetNamespace(), u.GetName()), Kind: kind, Namespace: u.GetNamespace(), Name: u.GetName(), Timestamp: at, WindowSeconds: window.Seconds(), Containers: []Container{}}
	if kind == "Node" {
		values, _, _ := unstructured.NestedStringMap(u.Object, "usage")
		s.Usage, err = quantities(values)
		if err != nil || s.Usage.CPUMilliCores == nil || s.Usage.MemoryBytes == nil {
			return Sample{}, invalid
		}
		return s, nil
	}
	containers, _, _ := unstructured.NestedSlice(u.Object, "containers")
	if len(containers) == 0 || len(containers) > 200 {
		return Sample{}, invalid
	}
	cpu, mem := float64(0), int64(0)
	names := map[string]bool{}
	for _, raw := range containers {
		c, ok := raw.(map[string]interface{})
		if !ok {
			return Sample{}, invalid
		}
		name, _, _ := unstructured.NestedString(c, "name")
		values, _, _ := unstructured.NestedStringMap(c, "usage")
		usage, err := quantities(values)
		if err != nil || usage.CPUMilliCores == nil || usage.MemoryBytes == nil || name == "" || names[name] {
			return Sample{}, invalid
		}
		names[name] = true
		cpu += *usage.CPUMilliCores
		if mem > math.MaxInt64-*usage.MemoryBytes {
			return Sample{}, invalid
		}
		mem += *usage.MemoryBytes
		s.Containers = append(s.Containers, Container{Name: name, Usage: usage})
	}
	if math.IsInf(cpu, 0) {
		return Sample{}, invalid
	}
	s.Usage = Resources{CPUMilliCores: &cpu, MemoryBytes: &mem}
	return s, nil
}
func configured(list corev1.ResourceList) Resources {
	values := map[string]string{}
	for name, q := range list {
		if name == corev1.ResourceCPU || name == corev1.ResourceMemory {
			values[string(name)] = q.String()
		}
	}
	out, _ := quantities(values)
	return out
}
func enrich(sample *Sample, u *unstructured.Unstructured) {
	if sample.Kind == "Node" {
		values, _, _ := unstructured.NestedStringMap(u.Object, "status", "allocatable")
		resources, err := quantities(values)
		if err == nil {
			sample.Allocatable = &resources
		}
		return
	}
	pod := corev1.Pod{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &pod); err != nil {
		return
	}
	requests := configured(podresources.PodRequests(&pod, podresources.PodResourcesOptions{}))
	limits := configured(podresources.PodLimits(&pod, podresources.PodResourcesOptions{}))
	// A sum of some container limits must not be presented as a finite Pod cap
	// while another container is unlimited. Per-container limits remain visible.
	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		complete := true
		for _, container := range append(append([]corev1.Container{}, pod.Spec.Containers...), pod.Spec.InitContainers...) {
			if _, ok := container.Resources.Limits[name]; !ok {
				complete = false
			}
		}
		if pod.Spec.Resources != nil {
			if _, ok := pod.Spec.Resources.Limits[name]; ok {
				complete = true
			}
		}
		if !complete {
			if name == corev1.ResourceCPU {
				limits.CPUMilliCores = nil
			} else {
				limits.MemoryBytes = nil
			}
		}
	}
	sample.Requests = &requests
	sample.Limits = &limits
	byName := map[string]corev1.ResourceRequirements{}
	for _, c := range pod.Spec.Containers {
		byName[c.Name] = c.Resources
	}
	for _, c := range pod.Spec.InitContainers {
		byName[c.Name] = c.Resources
	}
	for _, c := range pod.Spec.EphemeralContainers {
		byName[c.Name] = c.Resources
	}
	for i := range sample.Containers {
		res := byName[sample.Containers[i].Name]
		sample.Containers[i].Requests = configured(res.Requests)
		sample.Containers[i].Limits = configured(res.Limits)
	}
}
