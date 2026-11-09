package findings

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

func object(kind, name string, status map[string]interface{}) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]interface{}{"kind": kind, "metadata": map[string]interface{}{"name": name, "namespace": "team", "uid": name, "resourceVersion": "42"}, "status": status}}
	return u
}
func TestContainerAndWorkloadFindings(t *testing.T) {
	for _, tc := range []struct {
		kind, code string
		status     map[string]interface{}
	}{
		{"Pod", "container_crash_loop", map[string]interface{}{"containerStatuses": []interface{}{map[string]interface{}{"name": "app", "state": map[string]interface{}{"waiting": map[string]interface{}{"reason": "CrashLoopBackOff", "message": "SECRET-SENTINEL"}}}}}},
		{"Pod", "image_pull_failure", map[string]interface{}{"initContainerStatuses": []interface{}{map[string]interface{}{"name": "init", "state": map[string]interface{}{"waiting": map[string]interface{}{"reason": "ErrImagePull"}}}}}},
		{"Pod", "oom_killed", map[string]interface{}{"containerStatuses": []interface{}{map[string]interface{}{"name": "app", "state": map[string]interface{}{"terminated": map[string]interface{}{"reason": "OOMKilled"}}}}}},
		{"Pod", "previous_oom_kill", map[string]interface{}{"containerStatuses": []interface{}{map[string]interface{}{"name": "app", "lastState": map[string]interface{}{"terminated": map[string]interface{}{"reason": "OOMKilled"}}}}}},
		{"Pod", "pod_unschedulable", map[string]interface{}{"phase": "Pending", "conditions": []interface{}{map[string]interface{}{"type": "PodScheduled", "status": "False", "reason": "Unschedulable", "message": "SECRET-SENTINEL"}}}},
		{"Pod", "pod_failed", map[string]interface{}{"phase": "Failed"}},
		{"Deployment", "rollout_failed", map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}}}},
		{"Job", "job_failed", map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Failed", "status": "True"}}}},
		{"Node", "node_not_ready", map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "Unknown"}}}},
	} {
		t.Run(tc.code, func(t *testing.T) {
			items := Scan([]*unstructured.Unstructured{object(tc.kind, "app", tc.status)}, nil, time.Now())
			if len(items) != 1 || items[0].Code != tc.code || items[0].Resource.Version != "42" || len(items[0].NextSteps) == 0 {
				t.Fatalf("unexpected findings: %+v", items)
			}
			raw, _ := json.Marshal(items)
			if strings.Contains(string(raw), "SECRET-SENTINEL") {
				t.Fatal("free-text message leaked")
			}
		})
	}
}

func TestPendingReasonUsesCurrentPodSchedulerEvents(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	pod := object("Pod", "waiting", map[string]interface{}{
		"phase":      "Pending",
		"conditions": []interface{}{map[string]interface{}{"type": "PodScheduled", "status": "False", "reason": "Unschedulable"}},
	})
	pod.SetUID("pod-uid")
	makeEvent := func(name, uid, message string) *unstructured.Unstructured {
		event := object("Event", name, nil)
		event.SetUID(types.UID("event-" + name))
		event.Object["regarding"] = map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": uid}
		event.Object["type"] = "Warning"
		event.Object["reason"] = "FailedScheduling"
		event.Object["note"] = message
		event.Object["series"] = map[string]interface{}{"count": int64(3), "lastObservedTime": now.Format(time.RFC3339Nano)}
		return event
	}
	current := makeEvent("current", "pod-uid", "0/2 nodes available: 1 Insufficient cpu, 1 node(s) had untolerated taint dedicated=ops:NoSchedule; token=private-value")
	old := makeEvent("old", "old-pod-uid", "Insufficient memory")
	unrelated := makeEvent("unrelated", "another-pod-uid", "Insufficient memory")
	items := Scan([]*unstructured.Unstructured{pod, current, old, unrelated}, nil, now)
	if len(items) != 1 || items[0].Code != "pod_unschedulable" {
		t.Fatalf("expected one scheduling finding, got %+v", items)
	}
	finding := items[0]
	if len(finding.PendingBlockers) != 2 || finding.PendingBlockers[0].Code != "insufficient_cpu" || finding.PendingBlockers[1].Code != "untolerated_taint" {
		t.Fatalf("unexpected blockers: %+v", finding.PendingBlockers)
	}
	for _, blocker := range finding.PendingBlockers {
		if len(blocker.Evidence) != 1 || blocker.Evidence[0].EventID != "event-current" || blocker.Evidence[0].Count != 3 || blocker.Evidence[0].Reason != "FailedScheduling" {
			t.Fatalf("missing event citation: %+v", blocker)
		}
	}
	raw, _ := json.Marshal(finding)
	if strings.Contains(string(raw), "private-value") {
		t.Fatal("scheduler event credential-like text was not sanitized")
	}
	if !strings.Contains(string(raw), "Compare Pod requests") || !strings.Contains(string(raw), "Check node taints") {
		t.Fatalf("finding is missing specific next steps: %s", raw)
	}
}

func TestPendingPodWithNodeNameIgnoresHistoricalSchedulingEvents(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	pod := object("Pod", "waiting", map[string]interface{}{"phase": "Pending"})
	pod.SetUID("pod-uid")
	pod.Object["spec"] = map[string]interface{}{"nodeName": "worker-a"}
	pod.SetCreationTimestamp(metav1.NewTime(now.Add(-3 * time.Minute)))
	event := object("Event", "scheduled", nil)
	event.Object["regarding"] = map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": "pod-uid"}
	event.Object["type"] = "Warning"
	event.Object["reason"] = "FailedScheduling"
	event.Object["note"] = "0/1 nodes are available: Insufficient cpu"
	items := Scan([]*unstructured.Unstructured{pod, event}, nil, now)
	if len(items) != 1 || items[0].Code != "pod_pending" || len(items[0].PendingBlockers) != 0 {
		t.Fatalf("scheduled-but-pending Pod reused a historical scheduling event: %+v", items)
	}
}

func TestEventCountPrefersCoreCount(t *testing.T) {
	event := object("Event", "scheduled", nil)
	event.Object["count"] = int64(3)
	if got := eventCount(event); got != 3 {
		t.Fatalf("core count ignored: %d", got)
	}
	event.Object["deprecatedCount"] = int64(9)
	if got := eventCount(event); got != 3 {
		t.Fatalf("deprecated count overrode core count: %d", got)
	}
	event.Object["series"] = map[string]interface{}{"count": int64(12)}
	if got := eventCount(event); got != 12 {
		t.Fatalf("series count did not take precedence: %d", got)
	}
}

func TestPendingEventUsesLatestTimestamp(t *testing.T) {
	early, late := "2026-10-28T10:00:00Z", "2026-10-28T12:00:00Z"
	event := object("Event", "scheduled", nil)
	event.Object["regarding"] = map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": "pod-uid"}
	event.Object["type"] = "Warning"
	event.Object["reason"] = "FailedScheduling"
	event.Object["eventTime"] = early
	event.Object["lastTimestamp"] = late
	index := eventIndex([]*unstructured.Unstructured{event})
	if len(index) != 1 {
		t.Fatalf("event not indexed: %+v", index)
	}
	for _, events := range index {
		if len(events) != 1 || events[0].whenRaw != late {
			t.Fatalf("first-observation time hid the latest occurrence: %+v", events)
		}
	}
}

func TestPendingReasonAcceptsLegacyEventsAndKeepsGenericFallback(t *testing.T) {
	now := time.Now()
	pod := object("Pod", "waiting", map[string]interface{}{"phase": "Pending"})
	pod.SetUID("pod-uid")
	event := object("Event", "legacy", nil)
	event.Object["involvedObject"] = map[string]interface{}{"kind": "Pod", "name": "waiting", "namespace": "team", "uid": "pod-uid"}
	event.Object["type"] = "Warning"
	event.Object["reason"] = "FailedScheduling"
	event.Object["message"] = "0/1 nodes are available: Insufficient memory"
	items := Scan([]*unstructured.Unstructured{pod, event}, nil, now)
	if len(items) != 1 || len(items[0].PendingBlockers) != 1 || items[0].PendingBlockers[0].Code != "insufficient_memory" {
		t.Fatalf("legacy event was not explained: %+v", items)
	}

	oldPending := object("Pod", "old-pending", map[string]interface{}{"phase": "Pending"})
	oldPending.SetCreationTimestamp(metav1.NewTime(now.Add(-3 * time.Minute)))
	items = Scan([]*unstructured.Unstructured{oldPending}, nil, now)
	if len(items) != 1 || items[0].Code != "pod_pending" || len(items[0].PendingBlockers) != 0 {
		t.Fatalf("generic pending fallback changed: %+v", items)
	}
}

func TestCronJobForbidReportsScheduleTimesElapsedDuringActiveJob(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 2, 30, 0, time.UTC)
	cronJob := object("CronJob", "nightly", nil)
	cronJob.SetUID(types.UID("cron-uid"))
	cronJob.Object["spec"] = map[string]interface{}{"schedule": "* * * * *", "timeZone": "Etc/UTC", "concurrencyPolicy": "Forbid", "startingDeadlineSeconds": int64(90)}
	cronJob.Object["status"] = map[string]interface{}{"lastScheduleTime": "2026-10-28T12:00:00Z"}
	job := object("Job", "nightly-1", map[string]interface{}{"active": int64(1), "startTime": "2026-10-28T12:00:01Z"})
	job.SetOwnerReferences([]metav1.OwnerReference{{Kind: "CronJob", Name: cronJob.GetName(), UID: cronJob.GetUID()}})
	job.SetAnnotations(map[string]string{"batch.kubernetes.io/cronjob-scheduled-timestamp": "2026-10-28T12:00:00Z"})
	items := Scan([]*unstructured.Unstructured{cronJob, job}, map[string]bool{"CronJob": true, "Job": true}, now)
	if len(items) != 1 || items[0].Code != "cronjob_schedule_elapsed" {
		t.Fatalf("expected a bounded schedule elapsed finding, got %+v", items)
	}
	finding := items[0]
	if finding.Severity != "warning" || finding.Resource.Kind != "CronJob" || !strings.Contains(finding.Evidence.Value, "2 scheduled time(s)") || len(finding.Details) != 6 {
		t.Fatalf("schedule evidence is incomplete: %+v", finding)
	}
	joined, _ := json.Marshal(finding)
	for _, expected := range []string{"Etc/UTC", "Forbid", "startingDeadlineSeconds", "does not prove a Job was permanently missed"} {
		if !strings.Contains(string(joined), expected) {
			t.Errorf("finding lacks %q: %s", expected, joined)
		}
	}
}

func TestCronJobOverlapRequiresCurrentOwnedActiveJobsAndKnownScheduleZone(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 2, 30, 0, time.UTC)
	cronJob := object("CronJob", "worker", nil)
	cronJob.SetUID(types.UID("cron-uid"))
	cronJob.Object["spec"] = map[string]interface{}{"schedule": "* * * * *", "concurrencyPolicy": "Forbid"}
	makeJob := func(name string, uid types.UID, active int64) *unstructured.Unstructured {
		job := object("Job", name, map[string]interface{}{"active": active, "startTime": "2026-10-28T12:00:00Z"})
		job.SetOwnerReferences([]metav1.OwnerReference{{Kind: "CronJob", Name: cronJob.GetName(), UID: uid}})
		return job
	}
	items := Scan([]*unstructured.Unstructured{cronJob, makeJob("first", "cron-uid", 1), makeJob("stale", "old-uid", 1)}, map[string]bool{"CronJob": true, "Job": true}, now)
	if len(items) != 0 {
		t.Fatalf("stale owner or unspecified controller time zone produced schedule warning: %+v", items)
	}
	cronJob.Object["spec"].(map[string]interface{})["timeZone"] = "Etc/UTC"
	items = Scan([]*unstructured.Unstructured{cronJob, makeJob("first", "cron-uid", 1), makeJob("second", "cron-uid", 1)}, map[string]bool{"CronJob": true, "Job": true}, now)
	if len(items) != 1 || items[0].Code != "cronjob_concurrent_runs" || !strings.Contains(items[0].Evidence.Value, "2 active Jobs") {
		t.Fatalf("expected observed concurrent active Jobs, got %+v", items)
	}
	cronJob.Object["spec"].(map[string]interface{})["suspend"] = true
	items = Scan([]*unstructured.Unstructured{cronJob, makeJob("first", "cron-uid", 1)}, map[string]bool{"CronJob": true, "Job": true}, now)
	if len(items) != 0 {
		t.Fatalf("suspended CronJob produced a missed schedule estimate: %+v", items)
	}
}

func TestPDBAndResourceQuotaFindingsUseObservedStatus(t *testing.T) {
	pdb := object("PodDisruptionBudget", "web", map[string]interface{}{
		"currentHealthy":     int64(1),
		"desiredHealthy":     int64(2),
		"expectedPods":       int64(3),
		"disruptionsAllowed": int64(0),
	})
	quota := object("ResourceQuota", "team-budget", map[string]interface{}{
		"hard": map[string]interface{}{"requests.cpu": "1", "pods": "10", "limits.memory": "2Gi"},
		"used": map[string]interface{}{"requests.cpu": "800m", "pods": "10", "limits.memory": "1Gi"},
	})
	items := Scan([]*unstructured.Unstructured{pdb, quota}, nil, time.Now())
	if len(items) != 2 {
		t.Fatalf("expected PDB and quota findings, got %+v", items)
	}
	byCode := map[string]Finding{}
	for _, item := range items {
		byCode[item.Code] = item
	}
	pdbFinding, ok := byCode["pdb_below_desired_health"]
	if !ok || len(pdbFinding.Details) != 3 || pdbFinding.Resource.Kind != "PodDisruptionBudget" {
		t.Fatalf("unexpected PDB finding: %+v", pdbFinding)
	}
	quotaFinding, ok := byCode["resource_quota_limit_reached"]
	if !ok || quotaFinding.Severity != "critical" || len(quotaFinding.Details) != 2 {
		t.Fatalf("unexpected quota finding: %+v", quotaFinding)
	}
	if quotaFinding.Details[0].Field != "status.used[pods]" || !strings.Contains(quotaFinding.Details[0].Value, "100%") {
		t.Fatalf("quota details are not sorted by highest usage: %+v", quotaFinding.Details)
	}

	// A PDB that has no expected Pods and quota values safely below the threshold
	// must not create health findings.
	pdb.Object["status"] = map[string]interface{}{"currentHealthy": int64(0), "desiredHealthy": int64(0), "expectedPods": int64(0)}
	quota.Object["status"] = map[string]interface{}{"hard": map[string]interface{}{"pods": "10"}, "used": map[string]interface{}{"pods": "7"}}
	if got := Scan([]*unstructured.Unstructured{pdb, quota}, nil, time.Now()); len(got) != 0 {
		t.Fatalf("healthy or empty policy status produced findings: %+v", got)
	}
}

func TestLimitRangeReportsExistingContainerConstraintConflicts(t *testing.T) {
	pod := object("Pod", "web", map[string]interface{}{"phase": "Running"})
	pod.Object["spec"] = map[string]interface{}{"containers": []interface{}{
		map[string]interface{}{"name": "app", "resources": map[string]interface{}{
			"requests": map[string]interface{}{"cpu": "100m", "memory": "256Mi"},
			"limits":   map[string]interface{}{"cpu": "1", "memory": "2Gi"},
		}},
	}}
	rule := object("LimitRange", "container-policy", nil)
	rule.Object["spec"] = map[string]interface{}{"limits": []interface{}{
		map[string]interface{}{
			"type":                 "Container",
			"min":                  map[string]interface{}{"cpu": "200m"},
			"max":                  map[string]interface{}{"memory": "1Gi"},
			"maxLimitRequestRatio": map[string]interface{}{"cpu": "5"},
		},
	}}
	items := Scan([]*unstructured.Unstructured{pod, rule}, nil, time.Now())
	if len(items) != 1 || items[0].Code != "limitrange_conflict" || items[0].Resource.Kind != "Pod" || len(items[0].Details) != 3 {
		t.Fatalf("unexpected LimitRange finding: %+v", items)
	}
	joined, _ := json.Marshal(items[0].Details)
	for _, expected := range []string{"requests[cpu]", "limits[memory]", "resources[cpu]", "container-policy"} {
		if !strings.Contains(string(joined), expected) {
			t.Fatalf("missing constraint evidence %q in %s", expected, joined)
		}
	}
	otherNamespace := rule.DeepCopy()
	otherNamespace.SetNamespace("other")
	if got := Scan([]*unstructured.Unstructured{pod, otherNamespace}, nil, time.Now()); len(got) != 0 {
		t.Fatalf("cross-namespace LimitRange affected Pod: %+v", got)
	}
}

func TestImageHygieneFindingsAreBoundedToActivePods(t *testing.T) {
	for _, tc := range []struct {
		image string
		want  bool
	}{
		{"busybox", true},
		{"registry.example:5000/team/app", true},
		{"registry.example:5000/team/app:latest", true},
		{"registry.example:5000/team/app:v2", false},
		{"registry.example:5000/team/app:latest@sha256:abcd", false},
	} {
		if got := usesFloatingLatest(tc.image); got != tc.want {
			t.Errorf("usesFloatingLatest(%q)=%v, want %v", tc.image, got, tc.want)
		}
	}

	pod := func(namespace, name, phase, policy string) *unstructured.Unstructured {
		u := object("Pod", name, map[string]interface{}{"phase": phase})
		u.SetNamespace(namespace)
		container := map[string]interface{}{"name": "app", "image": "registry.example:5000/team/app:latest"}
		if policy != "" {
			container["imagePullPolicy"] = policy
		}
		u.Object["spec"] = map[string]interface{}{"containers": []interface{}{container}}
		return u
	}
	a := pod("alpha", "web-a", "Running", "IfNotPresent")
	b := pod("beta", "web-b", "Running", "Always")
	completed := pod("gamma", "finished", "Succeeded", "")
	items := Scan([]*unstructured.Unstructured{a, b, completed}, nil, time.Now())
	counts := map[string]int{}
	var shared Finding
	var latest Finding
	for _, item := range items {
		counts[item.Code]++
		if item.Code == "image_shared_across_namespaces" {
			shared = item
		}
		if item.Code == "image_latest_tag" && item.Resource.Namespace == "alpha" {
			latest = item
		}
	}
	if counts["image_latest_tag"] != 2 || counts["image_pull_policy_missing"] != 0 || counts["image_shared_across_namespaces"] != 1 {
		t.Fatalf("unexpected active image findings: %+v", counts)
	}
	if latest.ID == "" || len(latest.NextSteps) != 2 {
		t.Fatalf("latest tag pull policy was not explained: %+v", latest)
	}
	if shared.ID == "" || len(shared.Details) != 1 || shared.Details[0].Value != "alpha, beta" || shared.Resource.Conditions == nil || shared.Resource.Containers == nil {
		t.Fatalf("shared image finding is malformed: %+v", shared)
	}

	missing := pod("delta", "missing-policy", "Pending", "")
	items = Scan([]*unstructured.Unstructured{missing}, nil, time.Now())
	counts = map[string]int{}
	for _, item := range items {
		counts[item.Code]++
	}
	if counts["image_pull_policy_missing"] != 1 || counts["image_latest_tag"] != 1 {
		t.Fatalf("missing policy/latest tag findings were not returned: %+v", counts)
	}
	sensitive := pod("epsilon", "sensitive-image", "Running", "Always")
	containers, _, _ := unstructured.NestedSlice(sensitive.Object, "spec", "containers")
	containers[0].(map[string]interface{})["image"] = "registry.example/app/token=secret-value:v1"
	sensitive.Object["spec"].(map[string]interface{})["containers"] = containers
	items = Scan([]*unstructured.Unstructured{sensitive}, nil, time.Now())
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "secret-value") {
		t.Fatal("image findings exposed credential-like image text")
	}
}

func TestNodeRequestFindingsCountNativeSidecars(t *testing.T) {
	node := object("Node", "worker-a", map[string]interface{}{"allocatable": map[string]interface{}{"cpu": "1", "memory": "1Gi"}})
	node.SetNamespace("")
	pod := object("Pod", "sidecar", map[string]interface{}{"phase": "Running"})
	pod.Object["spec"] = map[string]interface{}{
		"nodeName": "worker-a",
		"containers": []interface{}{
			map[string]interface{}{"resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "300m", "memory": "100Mi"}}},
		},
		"initContainers": []interface{}{
			map[string]interface{}{"restartPolicy": "Always", "resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "600m", "memory": "100Mi"}}},
			map[string]interface{}{"resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "400m", "memory": "100Mi"}}},
		},
		"overhead": map[string]interface{}{"cpu": "100m", "memory": "50Mi"},
	}
	items := Scan([]*unstructured.Unstructured{node, pod}, nil, time.Now())
	if len(items) != 1 || items[0].Code != "node_capacity_pressure" {
		t.Fatalf("native sidecar request was not counted: %+v", items)
	}
	if len(items[0].Details) != 1 || !strings.Contains(items[0].Details[0].Value, "100%") {
		t.Fatalf("unexpected CPU pressure detail: %+v", items[0].Details)
	}
}

func TestAntiAffinitySchedulerMessageIsExplained(t *testing.T) {
	if !matchesBlocker("node_affinity", "0/1 nodes are available: 1 node(s) didn't match pod anti-affinity rules.") {
		t.Fatal("anti-affinity scheduler message was not recognized")
	}
}

func TestNodeRequestFindingsCountEffectiveScheduledPodRequests(t *testing.T) {
	node := object("Node", "worker-a", map[string]interface{}{"allocatable": map[string]interface{}{"cpu": "1", "memory": "1Gi"}})
	node.SetNamespace("")
	makePod := func(name, phase, nodeName string) *unstructured.Unstructured {
		pod := object("Pod", name, map[string]interface{}{"phase": phase})
		pod.Object["spec"] = map[string]interface{}{
			"nodeName": nodeName,
			"containers": []interface{}{
				map[string]interface{}{"resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "300m", "memory": "200Mi"}}},
				map[string]interface{}{"resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "300m", "memory": "200Mi"}}},
			},
			"initContainers": []interface{}{map[string]interface{}{"resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "900m", "memory": "100Mi"}}}},
			"overhead":       map[string]interface{}{"cpu": "100m", "memory": "50Mi"},
		}
		return pod
	}
	active := makePod("active", "Running", "worker-a") // effective request: max(app sum, init max) + overhead.
	finished := makePod("finished", "Succeeded", "worker-a")
	unassigned := makePod("unassigned", "Pending", "")
	items := Scan([]*unstructured.Unstructured{node, active, finished, unassigned}, nil, time.Now())
	if len(items) != 1 || items[0].Code != "node_capacity_pressure" {
		t.Fatalf("expected pressure based on active scheduled Pod only, got %+v", items)
	}
	finding := items[0]
	if finding.Resource.Name != "worker-a" || finding.Resource.Kind != "Node" || !strings.Contains(finding.Evidence.Value, "1 non-terminal scheduled Pods") {
		t.Fatalf("unexpected node request evidence: %+v", finding)
	}
	if len(finding.Details) != 1 || finding.Details[0].Field != "status.allocatable[cpu]" || !strings.Contains(finding.Details[0].Value, "100%") || !strings.Contains(finding.Details[0].Note, "not measured utilization") {
		t.Fatalf("expected CPU pressure detail and explicit utilization limitation, got %+v", finding.Details)
	}

	// Pod-level requests replace the container-derived aggregate; overhead is then added.
	active.Object["spec"].(map[string]interface{})["resources"] = map[string]interface{}{"requests": map[string]interface{}{"cpu": "200m", "memory": "100Mi"}}
	items = Scan([]*unstructured.Unstructured{node, active}, nil, time.Now())
	if len(items) != 0 {
		t.Fatalf("Pod-level requests should take precedence and remain below threshold: %+v", items)
	}
}

func TestNodeRequestFindingsMarkOvercommitCritical(t *testing.T) {
	node := object("Node", "worker-b", map[string]interface{}{"allocatable": map[string]interface{}{"cpu": "1", "memory": "1Gi"}})
	node.SetNamespace("")
	pod := object("Pod", "large", map[string]interface{}{"phase": "Running"})
	pod.Object["spec"] = map[string]interface{}{"nodeName": "worker-b", "containers": []interface{}{map[string]interface{}{"resources": map[string]interface{}{"requests": map[string]interface{}{"cpu": "1200m"}}}}}
	items := Scan([]*unstructured.Unstructured{node, pod}, nil, time.Now())
	if len(items) != 1 || items[0].Code != "node_request_overcommit" || items[0].Severity != "critical" || !strings.Contains(items[0].Details[0].Value, "120%") {
		t.Fatalf("expected critical overcommit finding, got %+v", items)
	}
}

func TestHighRestartFindingIncludesLastTerminationEvidence(t *testing.T) {
	pod := object("Pod", "restarting", map[string]interface{}{
		"phase": "Running",
		"containerStatuses": []interface{}{map[string]interface{}{
			"name":         "app",
			"restartCount": int64(7),
			"lastState": map[string]interface{}{"terminated": map[string]interface{}{
				"reason":   "OOMKilled",
				"exitCode": int64(137),
			}},
		}},
	})
	items := Scan([]*unstructured.Unstructured{pod}, nil, time.Now())
	var restart Finding
	for _, item := range items {
		if item.Code == "high_container_restarts" {
			restart = item
		}
	}
	if restart.ID == "" || restart.Severity != "warning" || restart.Evidence.Value != "7 restarts" || len(restart.Details) != 1 || !strings.Contains(restart.Details[0].Value, "OOMKilled") || !strings.Contains(restart.Details[0].Value, "137") {
		t.Fatalf("restart finding lacks bounded status evidence: %+v", restart)
	}

	low := pod.DeepCopy()
	low.Object["status"].(map[string]interface{})["containerStatuses"].([]interface{})[0].(map[string]interface{})["restartCount"] = int64(4)
	if got := Scan([]*unstructured.Unstructured{low}, nil, time.Now()); hasFinding(got, "high_container_restarts") {
		t.Fatalf("restart count below threshold produced finding: %+v", got)
	}
	completed := pod.DeepCopy()
	completed.Object["status"].(map[string]interface{})["phase"] = "Succeeded"
	if got := Scan([]*unstructured.Unstructured{completed}, nil, time.Now()); hasFinding(got, "high_container_restarts") {
		t.Fatalf("completed Pod produced active restart finding: %+v", got)
	}
}

func hasFinding(findings []Finding, code string) bool {
	for _, item := range findings {
		if item.Code == code {
			return true
		}
	}
	return false
}

func TestNoPrematureOrStaleStateFindings(t *testing.T) {
	now := time.Now()
	pending := object("Pod", "pending", map[string]interface{}{"phase": "Pending"})
	pending.SetCreationTimestamp(metav1.NewTime(now.Add(-time.Minute)))
	deployment := object("Deployment", "rolling", map[string]interface{}{"observedGeneration": int64(1), "conditions": []interface{}{map[string]interface{}{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded"}}})
	deployment.SetGeneration(2)
	completed := object("Pod", "completed", map[string]interface{}{"phase": "Succeeded", "containerStatuses": []interface{}{map[string]interface{}{"state": map[string]interface{}{"terminated": map[string]interface{}{"reason": "Completed"}}}}})
	deleting := object("Pod", "deleting", map[string]interface{}{"phase": "Failed"})
	deleting.SetDeletionTimestamp(&metav1.Time{Time: now})
	if items := Scan([]*unstructured.Unstructured{pending, deployment, completed, deleting}, nil, now); len(items) != 0 {
		t.Fatal(items)
	}
	pending.SetCreationTimestamp(metav1.NewTime(now.Add(-3 * time.Minute)))
	if items := Scan([]*unstructured.Unstructured{pending}, nil, now); len(items) != 1 || items[0].Code != "pod_pending" {
		t.Fatal(items)
	}
}
func TestServiceEndpointReadinessAndSync(t *testing.T) {
	service := object("Service", "web", nil)
	service.Object["spec"] = map[string]interface{}{"selector": map[string]interface{}{"app": "web"}}
	slice := object("EndpointSlice", "slice", nil)
	slice.SetLabels(map[string]string{"kubernetes.io/service-name": "web"})
	synced := map[string]bool{"Service": true, "EndpointSlice": true}
	for _, tc := range []struct {
		name      string
		endpoints []interface{}
		want      int
	}{
		{"empty", []interface{}{}, 1},
		{"ready", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}, "conditions": map[string]interface{}{"ready": true}}}, 0},
		{"omitted ready", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}}}, 0},
		{"not ready", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}, "conditions": map[string]interface{}{"ready": false}}}, 1},
		{"terminating", []interface{}{map[string]interface{}{"addresses": []interface{}{"10.0.0.1"}, "conditions": map[string]interface{}{"ready": true, "terminating": true}}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slice.Object["endpoints"] = tc.endpoints
			if got := Scan([]*unstructured.Unstructured{service, slice}, synced, time.Now()); len(got) != tc.want {
				t.Fatal(got)
			}
		})
	}
	if got := Scan([]*unstructured.Unstructured{service}, nil, time.Now()); len(got) != 0 {
		t.Fatal("incomplete inventory reported missing endpoints")
	}
	service.Object["spec"] = map[string]interface{}{"type": "ExternalName", "selector": map[string]interface{}{"app": "web"}}
	if got := Scan([]*unstructured.Unstructured{service}, synced, time.Now()); len(got) != 0 {
		t.Fatal(got)
	}
}
func TestStableOrderingAndPagination(t *testing.T) {
	a := object("Pod", "z", map[string]interface{}{"phase": "Failed"})
	b := object("Pod", "a", map[string]interface{}{"phase": "Failed"})
	items := Scan([]*unstructured.Unstructured{a, b}, nil, time.Now())
	if items[0].Resource.Name != "a" {
		t.Fatal(items)
	}
	page := Page(items, true, 1, 1)
	if page.Total != 2 || len(page.Items) != 1 || !page.Partial || page.Items[0].Resource.Name != "z" {
		t.Fatal(page)
	}
	if page = Page(items, false, 1, 100); len(page.Items) != 0 {
		t.Fatal(page)
	}
}

func TestTLSCertificateExpiryFindings(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		expiry time.Time
		code   string
	}{
		{"expired", now.Add(-time.Hour), "tls_certificate_expired"},
		{"expires soon", now.Add(10 * 24 * time.Hour), "tls_certificate_expiring"},
		{"outside window", now.Add(31 * 24 * time.Hour), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			secret := object("Secret", "edge-cert", map[string]interface{}{"clusterBrainTLS": map[string]interface{}{"parsed": true, "notAfter": tc.expiry.Format(time.RFC3339)}})
			items := Scan([]*unstructured.Unstructured{secret}, nil, now)
			if tc.code == "" {
				if len(items) != 0 {
					t.Fatal(items)
				}
				return
			}
			if len(items) != 1 || items[0].Code != tc.code {
				t.Fatalf("unexpected findings: %+v", items)
			}
		})
	}
}

func TestCertManagerFindingsUseSanitizedExpiryAndReadiness(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	certificate := object("Certificate", "edge", map[string]interface{}{
		"notAfter":   now.Add(10 * 24 * time.Hour).Format(time.RFC3339),
		"conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "False", "reason": "IssuerUnavailable"}},
	})
	items := Scan([]*unstructured.Unstructured{certificate}, nil, now)
	if len(items) != 2 {
		t.Fatalf("expected expiry and readiness findings, got %+v", items)
	}
	codes := map[string]bool{}
	for _, item := range items {
		codes[item.Code] = true
	}
	if !codes["cert_manager_certificate_expiring"] || !codes["cert_manager_certificate_not_ready"] {
		t.Fatalf("missing cert-manager findings: %+v", items)
	}
}
