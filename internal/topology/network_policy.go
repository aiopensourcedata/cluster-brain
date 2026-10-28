package topology

import (
	"fmt"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
)

const maxNetworkPolicyPairs = 10000

type policyPeer struct {
	podSelector       labels.Selector
	namespaceSelector labels.Selector
	hasPodSelector    bool
	hasNamespace      bool
}

func readSelector(object map[string]interface{}, fields ...string) (labels.Selector, bool) {
	raw, found, err := unstructured.NestedMap(object, fields...)
	if err != nil || !found {
		return nil, false
	}
	selector := metav1.LabelSelector{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &selector); err != nil {
		return nil, false
	}
	parsed, err := metav1.LabelSelectorAsSelector(&selector)
	return parsed, err == nil
}

func readPeer(raw map[string]interface{}) (policyPeer, bool) {
	if _, found, _ := unstructured.NestedMap(raw, "ipBlock"); found {
		return policyPeer{}, false
	}
	peer := policyPeer{}
	if _, peer.hasPodSelector, _ = unstructured.NestedMap(raw, "podSelector"); peer.hasPodSelector {
		peer.podSelector, peer.hasPodSelector = readSelector(raw, "podSelector")
		if !peer.hasPodSelector {
			return policyPeer{}, false
		}
	}
	if _, peer.hasNamespace, _ = unstructured.NestedMap(raw, "namespaceSelector"); peer.hasNamespace {
		peer.namespaceSelector, peer.hasNamespace = readSelector(raw, "namespaceSelector")
		if !peer.hasNamespace {
			return policyPeer{}, false
		}
	}
	return peer, peer.hasPodSelector || peer.hasNamespace
}

func peerMatches(peer policyPeer, source, namespace *unstructured.Unstructured, policyNamespace string) bool {
	if peer.hasNamespace {
		if namespace == nil || !peer.namespaceSelector.Matches(labels.Set(namespace.GetLabels())) {
			return false
		}
	} else if peer.hasPodSelector && source.GetNamespace() != policyNamespace {
		return false
	}
	return !peer.hasPodSelector || peer.podSelector.Matches(labels.Set(source.GetLabels()))
}

func policyPorts(rule map[string]interface{}) string {
	ports, _, _ := unstructured.NestedSlice(rule, "ports")
	if len(ports) == 0 {
		return "all ports"
	}
	parts := make([]string, 0, len(ports))
	for _, raw := range ports {
		port, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		protocol, _, _ := unstructured.NestedString(port, "protocol")
		if protocol == "" {
			protocol = "TCP"
		}
		value, found, _ := unstructured.NestedInt64(port, "port")
		if found {
			parts = append(parts, fmt.Sprintf("%s/%d", protocol, value))
		} else {
			parts = append(parts, protocol+"/named port")
		}
	}
	if len(parts) == 0 {
		return "ports unspecified"
	}
	return fmt.Sprint(parts)
}

// networkPolicyEdges returns Pod pairs covered by an observed NetworkPolicy
// allow rule. It does not calculate effective connectivity across policies.
func networkPolicyEdges(objects []*unstructured.Unstructured, present map[string]bool) ([]Edge, bool) {
	namespaces := map[string]*unstructured.Unstructured{}
	pods := []*unstructured.Unstructured{}
	for _, object := range objects {
		switch object.GetKind() {
		case "Namespace":
			namespaces[object.GetName()] = object
		case "Pod":
			pods = append(pods, object)
		}
	}
	edges := []Edge{}
	pairs := 0
	truncated := false
	evaluations := 0
	evaluate := func() bool {
		evaluations++
		if evaluations > 100000 {
			truncated = true
			return false
		}
		return true
	}
	appendPair := func(source, target, evidence, confidence string) bool {
		if pairs >= maxNetworkPolicyPairs {
			truncated = true
			return false
		}
		pairs++
		if present[source] && present[target] {
			edges = append(edges, Edge{Source: source, Target: target, Evidence: evidence, Confidence: confidence})
		}
		return true
	}
	for _, policy := range objects {
		if policy.GetKind() != "NetworkPolicy" || !present[cluster.ID("NetworkPolicy", policy.GetNamespace(), policy.GetName())] {
			continue
		}
		podSelector, found := readSelector(policy.Object, "spec", "podSelector")
		if !found {
			continue
		}
		targets := []*unstructured.Unstructured{}
		for _, pod := range pods {
			if pod.GetNamespace() == policy.GetNamespace() && podSelector.Matches(labels.Set(pod.GetLabels())) && present[cluster.ID("Pod", pod.GetNamespace(), pod.GetName())] {
				targets = append(targets, pod)
			}
		}
		policyID := cluster.ID("NetworkPolicy", policy.GetNamespace(), policy.GetName())
		for _, target := range targets {
			if !evaluate() {
				return edges, true
			}
			evidence := fmt.Sprintf("NetworkPolicy %s/%s podSelector matches Pod labels", policy.GetNamespace(), policy.GetName())
			if !appendPair(policyID, cluster.ID("Pod", target.GetNamespace(), target.GetName()), evidence, "confirmed") {
				return edges, true
			}
		}
		policyTypes, hasPolicyTypes, _ := unstructured.NestedStringSlice(policy.Object, "spec", "policyTypes")
		ingressRules, _, _ := unstructured.NestedSlice(policy.Object, "spec", "ingress")
		egressRules, _, _ := unstructured.NestedSlice(policy.Object, "spec", "egress")
		ingressEnabled, egressEnabled := true, len(egressRules) > 0
		if hasPolicyTypes {
			ingressEnabled, egressEnabled = false, false
			for _, policyType := range policyTypes {
				ingressEnabled = ingressEnabled || policyType == "Ingress"
				egressEnabled = egressEnabled || policyType == "Egress"
			}
		}
		if ingressEnabled {
			for ruleIndex, rawRule := range ingressRules {
				rule, ok := rawRule.(map[string]interface{})
				if !ok {
					continue
				}
				peers, _, _ := unstructured.NestedSlice(rule, "from")
				parsedPeers, allowAllPeers := parsePeerList(peers)
				for _, target := range targets {
					for _, source := range pods {
						if !evaluate() {
							return edges, true
						}
						if !peerListMatches(parsedPeers, allowAllPeers, source, namespaces, policy.GetNamespace()) {
							continue
						}
						evidence := fmt.Sprintf("NetworkPolicy %s/%s ingress rule %d matches (%s); effective reachability depends on other policies and CNI", policy.GetNamespace(), policy.GetName(), ruleIndex+1, policyPorts(rule))
						if !appendPair(cluster.ID("Pod", source.GetNamespace(), source.GetName()), cluster.ID("Pod", target.GetNamespace(), target.GetName()), evidence, "inferred") {
							return edges, true
						}
					}
				}
			}
		}
		if egressEnabled {
			for ruleIndex, rawRule := range egressRules {
				rule, ok := rawRule.(map[string]interface{})
				if !ok {
					continue
				}
				peers, _, _ := unstructured.NestedSlice(rule, "to")
				parsedPeers, allowAllPeers := parsePeerList(peers)
				for _, source := range targets {
					for _, target := range pods {
						if !evaluate() {
							return edges, true
						}
						if !peerListMatches(parsedPeers, allowAllPeers, target, namespaces, policy.GetNamespace()) {
							continue
						}
						evidence := fmt.Sprintf("NetworkPolicy %s/%s egress rule %d matches (%s); effective reachability depends on other policies and CNI", policy.GetNamespace(), policy.GetName(), ruleIndex+1, policyPorts(rule))
						if !appendPair(cluster.ID("Pod", source.GetNamespace(), source.GetName()), cluster.ID("Pod", target.GetNamespace(), target.GetName()), evidence, "inferred") {
							return edges, true
						}
					}
				}
			}
		}
	}
	return edges, truncated
}

func parsePeerList(rawPeers []interface{}) ([]policyPeer, bool) {
	if len(rawPeers) == 0 {
		return nil, true
	}
	peers := make([]policyPeer, 0, len(rawPeers))
	for _, raw := range rawPeers {
		peerMap, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		peer, ok := readPeer(peerMap)
		if ok {
			peers = append(peers, peer)
		}
	}
	return peers, false
}

func peerListMatches(peers []policyPeer, allowAll bool, pod *unstructured.Unstructured, namespaces map[string]*unstructured.Unstructured, policyNamespace string) bool {
	if allowAll {
		return true
	}
	for _, peer := range peers {
		if peerMatches(peer, pod, namespaces[pod.GetNamespace()], policyNamespace) {
			return true
		}
	}
	return false
}
