package findings

import (
	"fmt"
	"math"
	"sort"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const nodeRequestWarningRatio = 0.80

var capacityResources = []string{"cpu", "memory"}

type nodeRequestUsage struct {
	requests map[string]resource.Quantity
	pods     int
}

func parsedRequests(object map[string]interface{}, fields ...string) map[string]resource.Quantity {
	values, _, _ := unstructured.NestedStringMap(object, fields...)
	requests := map[string]resource.Quantity{}
	for _, name := range capacityResources {
		if text, ok := values[name]; ok {
			if quantity, err := resource.ParseQuantity(text); err == nil && quantity.Sign() >= 0 {
				requests[name] = quantity
			}
		}
	}
	return requests
}

func addRequest(target map[string]resource.Quantity, name string, value resource.Quantity) {
	current := target[name]
	current.Add(value)
	target[name] = current
}

func podEffectiveRequests(pod *unstructured.Unstructured) map[string]resource.Quantity {
	app := map[string]resource.Quantity{}
	for _, raw := range sliceAt(pod.Object, "spec", "containers") {
		container, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		for key, request := range parsedRequests(container, "resources", "requests") {
			addRequest(app, key, request)
		}
	}

	initMax := map[string]resource.Quantity{}
	for _, raw := range sliceAt(pod.Object, "spec", "initContainers") {
		container, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		// Native sidecars (restartPolicy: Always) run alongside app containers
		// for the Pod's lifetime and belong in the steady-state sum, not the
		// serial init-container maximum.
		restartPolicy, _, _ := unstructured.NestedString(container, "restartPolicy")
		for key, request := range parsedRequests(container, "resources", "requests") {
			if restartPolicy == "Always" {
				addRequest(app, key, request)
				continue
			}
			current := initMax[key]
			if request.Cmp(current) > 0 {
				initMax[key] = request
			}
		}
	}

	effective := map[string]resource.Quantity{}
	podLevel, _, _ := unstructured.NestedStringMap(pod.Object, "spec", "resources", "requests")
	overhead := parsedRequests(pod.Object, "spec", "overhead")
	for _, key := range capacityResources {
		request := app[key]
		initRequest := initMax[key]
		if initRequest.Cmp(request) > 0 {
			request = initRequest
		}
		if text, ok := podLevel[key]; ok {
			if override, err := resource.ParseQuantity(text); err == nil && override.Sign() >= 0 {
				request = override
			}
		}
		request.Add(overhead[key])
		effective[key] = request
	}
	return effective
}

func sliceAt(object map[string]interface{}, fields ...string) []interface{} {
	items, _, _ := unstructured.NestedSlice(object, fields...)
	return items
}

func nodeRequestFindings(objects []*unstructured.Unstructured) []Finding {
	nodes := map[string]*unstructured.Unstructured{}
	for _, u := range objects {
		if u.GetKind() == "Node" && u.GetDeletionTimestamp() == nil {
			nodes[u.GetName()] = u
		}
	}
	usage := map[string]*nodeRequestUsage{}
	for _, pod := range objects {
		if pod.GetKind() != "Pod" {
			continue
		}
		phase := cluster.Text(pod, "status", "phase")
		if phase == "Succeeded" || phase == "Failed" {
			continue
		}
		nodeName := cluster.Text(pod, "spec", "nodeName")
		if nodeName == "" || nodes[nodeName] == nil {
			continue
		}
		nodeUsage := usage[nodeName]
		if nodeUsage == nil {
			nodeUsage = &nodeRequestUsage{requests: map[string]resource.Quantity{}}
			usage[nodeName] = nodeUsage
		}
		nodeUsage.pods++
		for name, request := range podEffectiveRequests(pod) {
			addRequest(nodeUsage.requests, name, request)
		}
	}

	nodeNames := make([]string, 0, len(usage))
	for name := range usage {
		nodeNames = append(nodeNames, name)
	}
	sort.Strings(nodeNames)
	findings := []Finding{}
	for _, nodeName := range nodeNames {
		node := nodes[nodeName]
		nodeUsage := usage[nodeName]
		allocatable := parsedRequests(node.Object, "status", "allocatable")
		details := []FindingDetail{}
		overcommitted := false
		for _, name := range capacityResources {
			capacity, found := allocatable[name]
			if !found {
				continue
			}
			requested := nodeUsage.requests[name]
			if requested.Sign() == 0 {
				continue
			}
			ratio := math.Inf(1)
			if capacity.Sign() > 0 {
				ratio = requested.AsApproximateFloat64() / capacity.AsApproximateFloat64()
			}
			if ratio < nodeRequestWarningRatio && requested.Cmp(capacity) <= 0 {
				continue
			}
			if requested.Cmp(capacity) > 0 {
				overcommitted = true
			}
			percent := 10000
			if !math.IsInf(ratio, 1) {
				percent = int(math.Round(ratio * 100))
				if percent > 10000 {
					percent = 10000
				}
			}
			value := fmt.Sprintf("%s / %s (%d%%)", requested.String(), capacity.String(), percent)
			if capacity.Sign() == 0 {
				value = requested.String() + " requested against zero allocatable capacity"
			}
			details = append(details, FindingDetail{Field: "status.allocatable[" + name + "]", Value: value, Note: "Sum of effective requests for non-terminal Pods assigned to this Node; this is not measured utilization."})
		}
		if len(details) == 0 {
			continue
		}
		severity, code, title := "warning", "node_capacity_pressure", "Node requests are near allocatable capacity"
		if overcommitted {
			severity, code, title = "critical", "node_request_overcommit", "Node Pod requests exceed allocatable capacity"
		}
		findings = append(findings, Finding{
			ID:        cluster.ID("Node", "", nodeName) + "/" + code,
			Code:      code,
			Severity:  severity,
			Title:     title,
			Resource:  cluster.Summary(node),
			Evidence:  Evidence{Field: "Pod.spec.resources.requests", Value: fmt.Sprintf("Requests from %d non-terminal scheduled Pods compared with Node allocatable resources", nodeUsage.pods)},
			Details:   details,
			NextSteps: []string{"Review workload requests and placement before adding or moving workloads.", "Use the metrics view, when available, for actual resource utilization; requests are scheduling reservations, not usage."},
		})
	}
	return findings
}
