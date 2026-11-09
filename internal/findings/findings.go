// Package findings derives bounded, explainable health findings from cached objects.
package findings

import (
	"fmt"
	"sort"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type Evidence struct {
	Field     string `json:"field"`
	Value     string `json:"value"`
	Container string `json:"container,omitempty"`
}
type Finding struct {
	ID              string             `json:"id"`
	Code            string             `json:"code"`
	Severity        string             `json:"severity"`
	Title           string             `json:"title"`
	Resource        inventory.Resource `json:"resource"`
	Evidence        Evidence           `json:"evidence"`
	PendingBlockers []PendingBlocker   `json:"pendingBlockers,omitempty"`
	Details         []FindingDetail    `json:"details,omitempty"`
	NextSteps       []string           `json:"nextSteps"`
}
type Result struct {
	Items   []Finding `json:"items"`
	Total   int       `json:"total"`
	Partial bool      `json:"partial"`
	Notice  string    `json:"notice"`
}

// Scan reports observed states, not inferred root causes. Endpoint absence is
// evaluated only after the relevant inventories have completed initial sync.
func Scan(objects []*unstructured.Unstructured, synced map[string]bool, now time.Time) []Finding {
	out := []Finding{}
	add := func(u *unstructured.Unstructured, code, severity, title, field, value, container string, steps ...string) {
		out = append(out, Finding{ID: cluster.ID(u.GetKind(), u.GetNamespace(), u.GetName()) + "/" + code + "/" + container, Code: code, Severity: severity, Title: title, Resource: cluster.Summary(u), Evidence: Evidence{Field: field, Value: value, Container: container}, NextSteps: steps})
	}
	// Index ready endpoints once, rather than scanning all slices for each Service.
	readyServices := map[string]bool{}
	for _, u := range objects {
		if u.GetKind() != "EndpointSlice" || u.GetDeletionTimestamp() != nil {
			continue
		}
		service := u.GetLabels()["kubernetes.io/service-name"]
		endpoints, _, _ := unstructured.NestedSlice(u.Object, "endpoints")
		for _, raw := range endpoints {
			endpoint, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			ready, hasReady, _ := unstructured.NestedBool(endpoint, "conditions", "ready")
			terminating, _, _ := unstructured.NestedBool(endpoint, "conditions", "terminating")
			addresses, _, _ := unstructured.NestedStringSlice(endpoint, "addresses")
			// Kubernetes treats an omitted ready condition as unknown/ready for routing.
			if len(addresses) > 0 && (!hasReady || ready) && !terminating {
				readyServices[u.GetNamespace()+"/"+service] = true
			}
		}
	}
	pendingEvents := eventIndex(objects)
	limitRanges := map[string][]*unstructured.Unstructured{}
	for _, u := range objects {
		if u.GetKind() == "LimitRange" && u.GetDeletionTimestamp() == nil {
			limitRanges[u.GetNamespace()] = append(limitRanges[u.GetNamespace()], u)
		}
	}
	for namespace := range limitRanges {
		sort.Slice(limitRanges[namespace], func(i, j int) bool { return limitRanges[namespace][i].GetName() < limitRanges[namespace][j].GetName() })
	}
	for _, u := range objects {
		if u.GetDeletionTimestamp() != nil {
			continue
		}
		switch u.GetKind() {
		case "Pod":
			phase := cluster.Text(u, "status", "phase")
			for _, field := range []string{"containerStatuses", "initContainerStatuses"} {
				statuses, _, _ := unstructured.NestedSlice(u.Object, "status", field)
				for _, raw := range statuses {
					c, ok := raw.(map[string]interface{})
					if !ok {
						continue
					}
					name, _, _ := unstructured.NestedString(c, "name")
					restarts, hasRestarts, _ := unstructured.NestedInt64(c, "restartCount")
					if hasRestarts && restarts >= 5 && phase != "Succeeded" && phase != "Failed" {
						index := len(out)
						add(u, "high_container_restarts", "warning", "Container has restarted repeatedly", "status."+field+".restartCount", fmt.Sprintf("%d restarts", restarts), name, "Inspect recent events, probe results, and previous container logs if log access is enabled.", "Compare the last termination reason with resource limits and application startup behavior.")
						lastReason, _, _ := unstructured.NestedString(c, "lastState", "terminated", "reason")
						lastExit, hasExit, _ := unstructured.NestedInt64(c, "lastState", "terminated", "exitCode")
						if lastReason != "" || hasExit {
							value := lastReason
							if hasExit {
								if value != "" {
									value += "; "
								}
								value += fmt.Sprintf("exit code %d", lastExit)
							}
							out[index].Details = []FindingDetail{{Field: "status." + field + ".lastState.terminated", Value: value}}
						}
					}
					reason, _, _ := unstructured.NestedString(c, "state", "waiting", "reason")
					path := "status." + field + ".state.waiting.reason"
					switch reason {
					case "CrashLoopBackOff":
						add(u, "container_crash_loop", "critical", "Container is repeatedly failing", path, reason, name, "Inspect recent and previous container logs.", "Check startup configuration and probe failures.")
					case "ImagePullBackOff", "ErrImagePull", "InvalidImageName":
						add(u, "image_pull_failure", "critical", "Container image cannot be started", path, reason, name, "Inspect Pod events for registry, image tag, and authentication failures.")
					case "CreateContainerConfigError", "CreateContainerError", "RunContainerError":
						add(u, "container_start_failure", "critical", "Container cannot start", path, reason, name, "Inspect Pod events and referenced configuration without exposing Secret contents.")
					}
					current, _, _ := unstructured.NestedString(c, "state", "terminated", "reason")
					previous, _, _ := unstructured.NestedString(c, "lastState", "terminated", "reason")
					if current == "OOMKilled" {
						add(u, "oom_killed", "critical", "Container was OOM-killed", "status."+field+".state.terminated.reason", current, name, "Compare memory usage with configured limits; inspect the application's memory behavior.")
					} else if previous == "OOMKilled" {
						add(u, "previous_oom_kill", "warning", "Previous container instance was OOM-killed", "status."+field+".lastState.terminated.reason", previous, name, "Check restart timing and memory limits; the current instance may have recovered.")
					}
				}
			}
			if phase == "Failed" {
				add(u, "pod_failed", "critical", "Pod has failed", "status.phase", phase, "", "Inspect termination status and Pod events.")
			}
			if phase == "Pending" {
				unschedulable := false
				conditions, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
				for _, raw := range conditions {
					c, ok := raw.(map[string]interface{})
					if ok && c["type"] == "PodScheduled" && c["status"] == "False" && c["reason"] == "Unschedulable" {
						unschedulable = true
					}
				}
				// FailedScheduling events persist for about an hour. If the Pod
				// already has a node, those events are historical and must not
				// turn an image/volume/other pending state into unschedulable.
				nodeName, _, _ := unstructured.NestedString(u.Object, "spec", "nodeName")
				blockers := blockersForPod(u, pendingEvents)
				if unschedulable || (nodeName == "" && len(blockers) > 0) {
					field, value := "events.reason", "Warning FailedScheduling events"
					if unschedulable {
						field, value = "status.conditions.PodScheduled", "False: Unschedulable"
					}
					index := len(out)
					add(u, "pod_unschedulable", "warning", "Pod cannot be scheduled", field, value, "", pendingNextSteps(blockers)...)
					out[index].PendingBlockers = blockers
				} else if created := u.GetCreationTimestamp(); !created.IsZero() && now.Sub(created.Time) >= 2*time.Minute {
					add(u, "pod_pending", "warning", "Pod has remained pending for at least two minutes", "status.phase", phase, "", "Inspect init container status, image pulls, scheduling, and volume events.")
				}
			}
			if details := limitRangeViolations(u, limitRanges[u.GetNamespace()]); len(details) > 0 {
				index := len(out)
				add(u, "limitrange_conflict", "warning", "Container resources conflict with LimitRange", "spec.containers.resources", "Observed values fall outside a configured container constraint", "", "Review the namespace LimitRange and the Pod's effective resource requests and limits. Existing Pods are not retroactively defaulted.")
				out[index].Details = details
			}
		case "Node":
			for _, c := range cluster.Summary(u).Conditions {
				if c.Type == "Ready" && c.Status != "True" {
					add(u, "node_not_ready", "critical", "Node is not Ready", "status.conditions.Ready", c.Status, "", "Inspect Node conditions, kubelet connectivity, and recent events.")
				}
				if (c.Type == "MemoryPressure" || c.Type == "DiskPressure" || c.Type == "PIDPressure") && c.Status == "True" {
					add(u, "node_"+c.Type, "warning", "Node reports "+c.Type, "status.conditions."+c.Type, c.Status, "", "Inspect node capacity and workloads consuming the constrained resource.")
				}
			}
		case "Deployment":
			if cluster.Number(u, "status", "observedGeneration") < u.GetGeneration() {
				continue
			}
			for _, c := range cluster.Summary(u).Conditions {
				if c.Type == "Progressing" && c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
					add(u, "rollout_failed", "critical", "Deployment exceeded its rollout deadline", "status.conditions.Progressing", c.Reason, "", "Inspect owned ReplicaSets, Pod conditions, probes, and events.")
				}
				if c.Type == "ReplicaFailure" && c.Status == "True" {
					add(u, "replica_failure", "critical", "Deployment reports a replica failure", "status.conditions.ReplicaFailure", "True", "", "Inspect quota, admission, ReplicaSet, and Pod creation events.")
				}
			}
		case "Job":
			for _, c := range cluster.Summary(u).Conditions {
				if c.Type == "Failed" && c.Status == "True" {
					add(u, "job_failed", "critical", "Job has failed", "status.conditions.Failed", "True", "", "Inspect Job and Pod events, exit status, retry limits, and recent logs.")
				}
			}
		case "Service":
			selector, _, _ := unstructured.NestedStringMap(u.Object, "spec", "selector")
			if synced["EndpointSlice"] && synced["Service"] && len(selector) > 0 && cluster.Text(u, "spec", "type") != "ExternalName" && !readyServices[u.GetNamespace()+"/"+u.GetName()] {
				add(u, "service_no_ready_endpoints", "warning", "Service has no ready published endpoints", "EndpointSlice.endpoints.conditions.ready", "No ready non-terminating addresses in cached slices", "", "Check Service selectors, Pod readiness, EndpointSlices, and inventory freshness. This does not prove a traffic outage.")
			}
		case "PodDisruptionBudget":
			current, desired, expected, allowed, unhealthy := pdbHealth(u)
			if unhealthy {
				index := len(out)
				add(u, "pdb_below_desired_health", "warning", "PodDisruptionBudget is below its desired healthy count", "status.currentHealthy", fmt.Sprintf("%d of %d desired healthy Pods; %d expected", current, desired, expected), "", "Inspect selected Pod readiness and recent events before planning a voluntary disruption.", "Check whether an ongoing rollout or unavailable replica is preventing the budget from recovering.")
				out[index].Details = []FindingDetail{
					{Field: "status.currentHealthy", Value: fmt.Sprintf("%d", current)},
					{Field: "status.desiredHealthy", Value: fmt.Sprintf("%d", desired)},
					{Field: "status.disruptionsAllowed", Value: fmt.Sprintf("%d voluntary disruptions currently allowed", allowed)},
				}
			}
		case "ResourceQuota":
			details, critical, dimensionCount := quotaFindings(u)
			if dimensionCount > 0 {
				severity, code, title := "warning", "resource_quota_near_limit", "ResourceQuota is near a hard limit"
				if critical {
					severity, code, title = "critical", "resource_quota_limit_reached", "ResourceQuota hard limit reached or exceeded"
				}
				index := len(out)
				add(u, code, severity, title, "status.used", fmt.Sprintf("%d quota dimensions at or above %d%% of hard limits", dimensionCount, int(quotaWarningRatio*100)), "", "Review the cited quota dimensions and identify the workloads consuming them.", "Check pending admission events and request changes through the normal approval process.")
				out[index].Details = details
			}
		}
	}
	out = append(out, cronJobFindings(objects, synced, now)...)
	out = append(out, imageHygieneFindings(objects)...)
	out = append(out, tlsCertificateFindings(objects, now)...)
	out = append(out, nodeRequestFindings(objects)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Severity != out[j].Severity {
			return out[i].Severity == "critical"
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func Page(items []Finding, partial bool, limit, offset int) Result {
	total := len(items)
	offset = min(offset, total)
	return Result{Items: items[offset:min(offset+limit, total)], Total: total, Partial: partial, Notice: fmt.Sprintf("Observed cached states, not root-cause diagnoses. Showing at most %d findings. Initial sync and watch errors can leave evidence incomplete or stale. Previous OOM kills may describe a recovered container.", limit)}
}
