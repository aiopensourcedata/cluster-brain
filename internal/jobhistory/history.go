// Package jobhistory summarizes recent Jobs from the current Kubernetes cache.
package jobhistory

import (
	"sort"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const maxRecentJobs = 50

type Entry struct {
	Resource            inventory.Resource `json:"resource"`
	CronJob             string             `json:"cronJob,omitempty"`
	Active              int64              `json:"active"`
	Succeeded           int64              `json:"succeeded"`
	Failed              int64              `json:"failed"`
	BackoffLimit        int64              `json:"backoffLimit"`
	BackoffLimitDefault bool               `json:"backoffLimitDefault"`
	BackoffLimitReached bool               `json:"backoffLimitReached"`
	StartedAt           string             `json:"startedAt,omitempty"`
	CompletedAt         string             `json:"completedAt,omitempty"`
}

type Result struct {
	Items     []Entry `json:"items"`
	Total     int     `json:"total"`
	Truncated bool    `json:"truncated"`
	Partial   bool    `json:"partial"`
	Notice    string  `json:"notice"`
}

func observedTime(u *unstructured.Unstructured, fields ...string) string {
	text := cluster.Text(u, fields...)
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339)
}

// Build returns up to 50 Jobs sorted newest first. Backoff limit uses the
// Kubernetes default of six when spec.backoffLimit is absent.
func Build(objects []*unstructured.Unstructured, synced map[string]bool) Result {
	result := Result{Items: []Entry{}, Partial: !synced["Job"] || !synced["CronJob"], Notice: "Recent Job status from cached Kubernetes objects. Older Jobs may have been removed by CronJob history limits; failed Pod counts can lag during reconciliation."}
	byID := map[string]*unstructured.Unstructured{}
	for _, object := range objects {
		byID[cluster.ID(object.GetKind(), object.GetNamespace(), object.GetName())] = object
	}
	jobs := []*unstructured.Unstructured{}
	for _, object := range objects {
		if object.GetKind() == "Job" && object.GetDeletionTimestamp() == nil {
			jobs = append(jobs, object)
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		left, right := jobs[i].GetCreationTimestamp(), jobs[j].GetCreationTimestamp()
		if !left.Time.Equal(right.Time) {
			return left.Time.After(right.Time)
		}
		return cluster.ID("Job", jobs[i].GetNamespace(), jobs[i].GetName()) < cluster.ID("Job", jobs[j].GetNamespace(), jobs[j].GetName())
	})
	result.Total = len(jobs)
	result.Truncated = result.Total > maxRecentJobs
	if len(jobs) > maxRecentJobs {
		jobs = jobs[:maxRecentJobs]
	}
	for _, job := range jobs {
		entry := Entry{Resource: cluster.Summary(job), Active: cluster.Number(job, "status", "active"), Succeeded: cluster.Number(job, "status", "succeeded"), Failed: cluster.Number(job, "status", "failed"), BackoffLimit: 6, BackoffLimitDefault: true, StartedAt: observedTime(job, "status", "startTime"), CompletedAt: observedTime(job, "status", "completionTime")}
		if limit, found, _ := unstructured.NestedInt64(job.Object, "spec", "backoffLimit"); found {
			entry.BackoffLimit, entry.BackoffLimitDefault = limit, false
		}
		// Kubernetes marks a Job failed only when failures exceed the retry
		// limit. At failed == backoffLimit one retry still remains.
		entry.BackoffLimitReached = entry.Failed > entry.BackoffLimit
		for _, owner := range job.GetOwnerReferences() {
			if owner.Kind != "CronJob" {
				continue
			}
			cronJob := byID[cluster.ID("CronJob", job.GetNamespace(), owner.Name)]
			if cronJob != nil && (owner.UID == "" || owner.UID == cronJob.GetUID()) {
				entry.CronJob = cronJob.GetName()
				break
			}
		}
		result.Items = append(result.Items, entry)
	}
	return result
}
