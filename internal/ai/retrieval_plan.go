package ai

import (
	"fmt"
	"sort"

	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const StatusFirst = "status-first-v1"
const Priority = "priority-v1"

type toolCall struct {
	name   string
	target tools.Target
	reason string
}

func (r Investigation) strategy() string {
	if r.RetrievalStrategy == "" {
		return StatusFirst
	}
	return r.RetrievalStrategy
}

func planCalls(r Investigation, scope tools.Scope, plan []string) []toolCall {
	calls := []toolCall{}
	seen := map[string]bool{}
	add := func(name string, target tools.Target, reason string) {
		allowed := false
		for _, known := range tools.Names {
			allowed = allowed || known == name
		}
		if !allowed || name == "logs" && !r.IncludeLogs {
			return
		}
		key := name + ":" + target.ID()
		if !seen[key] {
			calls = append(calls, toolCall{name, target, reason})
			seen[key] = true
		}
	}
	if !r.IncludeRelated {
		for _, name := range plan {
			// The related_resources tool builds a namespace-wide topology and
			// can return identities outside the single approved target. It is
			// available only after the operator approves a related scope.
			if name == "related_resources" {
				continue
			}
			add(name, r.Target, "selected_tool")
		}
	} else {
		for _, resource := range scope.Resources {
			add("resource_status", targetOf(resource), "approved_status")
		}
		add("related_resources", r.Target, "approved_relationships")
		for _, name := range plan {
			if name == "resource_status" || name == "related_resources" {
				continue
			}
			for _, resource := range scope.Resources {
				target := targetOf(resource)
				if name == "rollout" && target.Kind != "Deployment" || name == "logs" && target.Kind != "Pod" || name == "metrics" && target.Kind != "Pod" && target.Kind != "Node" || name == "recent_changes" && target != r.Target {
					continue
				}
				add(name, target, "selected_tool")
			}
		}
	}
	if r.strategy() != Priority {
		return calls
	}
	resources := map[string]inventory.Resource{}
	comparisonID := ""
	for _, resource := range scope.Resources {
		resources[targetOf(resource).ID()] = resource
		if targetOf(resource) != r.Target && healthyStatus(resource.Status) && (comparisonID == "" || targetOf(resource).ID() < comparisonID) {
			comparisonID = targetOf(resource).ID()
		}
	}
	add("resource_status", r.Target, "root_status")
	for _, resource := range scope.Resources {
		target := targetOf(resource)
		if target == r.Target || concerningStatus(resource.Status) {
			add("events", target, "warning_check")
			add("health_findings", target, "health_check")
		}
	}
	rank := func(call toolCall) int {
		status := resources[call.target.ID()].Status
		if call.name == "resource_status" {
			switch {
			case call.target == r.Target:
				return 0
			case concerningStatus(status):
				return 10
			case call.target.ID() == comparisonID:
				return 15
			default:
				return 40
			}
		}
		if call.target == r.Target || concerningStatus(status) {
			if call.name == "events" {
				return 20
			}
			if call.name == "health_findings" {
				return 25
			}
		}
		switch call.name {
		case "events", "health_findings":
			return 45
		case "related_resources":
			return 50
		case "rollout":
			return 60
		case "metrics":
			return 70
		case "logs":
			return 80
		default:
			return 90
		}
	}
	sort.SliceStable(calls, func(i, j int) bool {
		if rank(calls[i]) != rank(calls[j]) {
			return rank(calls[i]) < rank(calls[j])
		}
		if calls[i].target.ID() != calls[j].target.ID() {
			return calls[i].target.ID() < calls[j].target.ID()
		}
		return calls[i].name < calls[j].name
	})
	for i := range calls {
		if calls[i].name == "resource_status" {
			switch rank(calls[i]) {
			case 0:
				calls[i].reason = "root_status"
			case 10:
				calls[i].reason = "attention_status"
			case 15:
				calls[i].reason = "comparison_status"
			}
		}
	}
	return calls
}

func targetOf(r inventory.Resource) tools.Target {
	return tools.Target{Kind: r.Kind, Namespace: r.Namespace, Name: r.Name}
}

func replicas(status string) (int, int, bool) {
	var ready, desired int
	n, err := fmt.Sscanf(status, "%d/%d ready", &ready, &desired)
	return ready, desired, err == nil && n == 2 && ready >= 0 && desired >= 0 && fmt.Sprintf("%d/%d ready", ready, desired) == status
}
func healthyStatus(status string) bool {
	if status == "Ready" || status == "Complete" || status == "Succeeded" {
		return true
	}
	ready, desired, ok := replicas(status)
	return ok && ready == desired
}
func concerningStatus(status string) bool {
	switch status {
	case "Pending", "NotReady", "Failed", "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError", "CreateContainerError", "RunContainerError", "OOMKilled", "Reconciling":
		return true
	}
	ready, desired, ok := replicas(status)
	return ok && ready < desired
}
