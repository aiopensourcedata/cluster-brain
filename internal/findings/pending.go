package findings

import (
	"sort"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const maxSchedulerEventsPerPod = 100

// PendingEventEvidence is a bounded citation to a scheduler Event. Message is
// best-effort sanitized and is never treated as a trusted instruction.
type PendingEventEvidence struct {
	EventID  string `json:"eventId"`
	Reason   string `json:"reason"`
	LastSeen string `json:"lastSeen,omitempty"`
	Count    int64  `json:"count,omitempty"`
	Message  string `json:"message,omitempty"`
}

type PendingBlocker struct {
	Code     string                 `json:"code"`
	Title    string                 `json:"title"`
	Summary  string                 `json:"summary"`
	Evidence []PendingEventEvidence `json:"evidence"`
}

type pendingEvent struct {
	object  *unstructured.Unstructured
	when    time.Time
	whenRaw string
}

func eventText(u *unstructured.Unstructured, paths ...string) string {
	for _, path := range paths {
		if value, found, _ := unstructured.NestedString(u.Object, strings.Split(path, ".")...); found && value != "" {
			return value
		}
	}
	return ""
}

func eventIndex(objects []*unstructured.Unstructured) map[string][]pendingEvent {
	index := map[string][]pendingEvent{}
	for _, u := range objects {
		if u.GetKind() != "Event" || u.GetDeletionTimestamp() != nil {
			continue
		}
		if eventText(u, "reason") != "FailedScheduling" || eventText(u, "type") != "Warning" {
			continue
		}
		path := []string{"regarding"}
		if _, found, _ := unstructured.NestedMap(u.Object, path...); !found {
			path = []string{"involvedObject"}
		}
		kind, _, _ := unstructured.NestedString(u.Object, append(path, "kind")...)
		name, _, _ := unstructured.NestedString(u.Object, append(path, "name")...)
		ns, _, _ := unstructured.NestedString(u.Object, append(path, "namespace")...)
		uid, _, _ := unstructured.NestedString(u.Object, append(path, "uid")...)
		if kind != "Pod" || name == "" {
			continue
		}
		if ns == "" {
			ns = u.GetNamespace()
		}
		key := eventNameKey(ns, name)
		if uid != "" {
			key = eventUIDKey(ns, uid)
		}
		// lastTimestamp is the latest core/v1 observation. eventTime is the
		// first observation and must not hide a later occurrence.
		lastSeen := eventText(u, "series.lastObservedTime", "lastTimestamp", "deprecatedLastTimestamp", "eventTime")
		if lastSeen == "" {
			created := u.GetCreationTimestamp()
			if !created.IsZero() {
				lastSeen = created.UTC().Format(time.RFC3339)
			}
		}
		parsed, _ := time.Parse(time.RFC3339Nano, lastSeen)
		index[key] = append(index[key], pendingEvent{object: u, when: parsed, whenRaw: lastSeen})
	}
	for key := range index {
		sort.Slice(index[key], func(i, j int) bool { return index[key][i].when.After(index[key][j].when) })
		if len(index[key]) > maxSchedulerEventsPerPod {
			index[key] = index[key][:maxSchedulerEventsPerPod]
		}
	}
	return index
}

func eventUIDKey(namespace, uid string) string   { return namespace + "/uid/" + uid }
func eventNameKey(namespace, name string) string { return namespace + "/name/" + name }

func schedulingEventKey(pod *unstructured.Unstructured) string {
	if uid := string(pod.GetUID()); uid != "" {
		return eventUIDKey(pod.GetNamespace(), uid)
	}
	return eventNameKey(pod.GetNamespace(), pod.GetName())
}

func eventCount(u *unstructured.Unstructured) int64 {
	if count, found, _ := unstructured.NestedInt64(u.Object, "series", "count"); found && count > 0 {
		return count
	}
	if count, found, _ := unstructured.NestedInt64(u.Object, "count"); found && count > 0 {
		return count
	}
	if count, found, _ := unstructured.NestedInt64(u.Object, "deprecatedCount"); found && count > 0 {
		return count
	}
	return 1
}

type blockerDefinition struct{ code, title, summary string }

var schedulerBlockers = []blockerDefinition{
	{"insufficient_cpu", "Insufficient CPU", "Scheduler events report that available node CPU does not satisfy this Pod's request."},
	{"insufficient_memory", "Insufficient memory", "Scheduler events report that available node memory does not satisfy this Pod's request."},
	{"node_affinity", "Affinity or selector mismatch", "Scheduler events report that eligible nodes do not match this Pod's node or pod affinity or node selector."},
	{"untolerated_taint", "Untolerated node taint", "Scheduler events report a node taint this Pod does not tolerate."},
	{"unbound_pvc", "PersistentVolumeClaim is not bound", "Scheduler events report an unbound claim blocking this Pod's scheduling."},
	{"resource_quota", "Resource quota limit", "Scheduler events report a quota constraint affecting this Pod."},
	{"pod_capacity", "Node Pod capacity", "Scheduler events report that eligible nodes cannot admit another Pod."},
}

func matchesBlocker(code, message string) bool {
	m := strings.ToLower(message)
	switch code {
	case "insufficient_cpu":
		return strings.Contains(m, "insufficient cpu")
	case "insufficient_memory":
		return strings.Contains(m, "insufficient memory")
	case "node_affinity":
		return strings.Contains(m, "node affinity") || strings.Contains(m, "pod affinity") ||
			strings.Contains(m, "anti-affinity") || strings.Contains(m, "anti affinity") ||
			strings.Contains(m, "node selector")
	case "untolerated_taint":
		return strings.Contains(m, "untolerated taint")
	case "unbound_pvc":
		return strings.Contains(m, "unbound immediate persistentvolumeclaim") || strings.Contains(m, "unbound pvc")
	case "resource_quota":
		return strings.Contains(m, "exceeded quota") || strings.Contains(m, "quota exceeded")
	case "pod_capacity":
		return strings.Contains(m, "too many pods") || strings.Contains(m, "maximum number of pods")
	default:
		return false
	}
}

func blockersForPod(pod *unstructured.Unstructured, index map[string][]pendingEvent) []PendingBlocker {
	type evidenceItem struct {
		item PendingEventEvidence
		when time.Time
	}
	type aggregate struct {
		evidence []evidenceItem
	}
	byCode := map[string]*aggregate{}
	for _, event := range index[schedulingEventKey(pod)] {
		u := event.object
		message := eventText(u, "note", "message")
		if message == "" {
			continue
		}
		for _, definition := range schedulerBlockers {
			if !matchesBlocker(definition.code, message) {
				continue
			}
			group := byCode[definition.code]
			if group == nil {
				group = &aggregate{evidence: []evidenceItem{}}
				byCode[definition.code] = group
			}
			eventID := string(u.GetUID())
			if eventID == "" {
				eventID = u.GetName()
			}
			item := PendingEventEvidence{EventID: eventID, Reason: "FailedScheduling", LastSeen: event.whenRaw, Count: eventCount(u), Message: sanitize.Bound(sanitize.Text(message), 384)}
			group.evidence = append(group.evidence, evidenceItem{item: item, when: event.when})
		}
	}
	result := make([]PendingBlocker, 0, len(byCode))
	for _, definition := range schedulerBlockers {
		group := byCode[definition.code]
		if group == nil {
			continue
		}
		sort.Slice(group.evidence, func(i, j int) bool { return group.evidence[i].when.After(group.evidence[j].when) })
		refs := make([]PendingEventEvidence, 0, 2)
		seen := map[string]bool{}
		for _, item := range group.evidence {
			if seen[item.item.EventID] {
				continue
			}
			seen[item.item.EventID] = true
			refs = append(refs, item.item)
			if len(refs) == 2 {
				break
			}
		}
		result = append(result, PendingBlocker{Code: definition.code, Title: definition.title, Summary: definition.summary, Evidence: refs})
	}
	return result
}

func pendingNextSteps(blockers []PendingBlocker) []string {
	steps := []string{"Review the cited FailedScheduling events and confirm they are current."}
	if len(blockers) == 0 {
		return append(steps, "Inspect requests, affinity and selectors, tolerations, persistent volume claims, and namespace quota.")
	}
	seen := map[string]bool{}
	for _, blocker := range blockers {
		var step string
		switch blocker.Code {
		case "insufficient_cpu", "insufficient_memory":
			step = "Compare Pod requests with node allocatable capacity; scheduling uses requests, not current utilization."
		case "node_affinity":
			step = "Check required node affinity, nodeSelector labels, and pod affinity or anti-affinity rules."
		case "untolerated_taint":
			step = "Check node taints and whether the workload's tolerations match them."
		case "unbound_pvc":
			step = "Inspect the referenced PersistentVolumeClaims, StorageClass, and binding events."
		case "resource_quota":
			step = "Inspect namespace ResourceQuota usage and admission events."
		case "pod_capacity":
			step = "Check node Pod capacity and current scheduled Pod count."
		}
		if step != "" && !seen[step] {
			seen[step] = true
			steps = append(steps, step)
		}
	}
	return steps
}
