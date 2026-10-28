package findings

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/robfig/cron/v3"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	maxCronScheduleTicks = 100
	maxCronJobNames      = 5
)

func parseObservedTime(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return parsed, err == nil
}

func activeChildJobs(cronJob *unstructured.Unstructured, objects []*unstructured.Unstructured) []*unstructured.Unstructured {
	jobs := []*unstructured.Unstructured{}
	for _, job := range objects {
		if job.GetKind() != "Job" || job.GetNamespace() != cronJob.GetNamespace() || job.GetDeletionTimestamp() != nil || cluster.Number(job, "status", "active") < 1 {
			continue
		}
		for _, owner := range job.GetOwnerReferences() {
			if owner.Kind == "CronJob" && owner.Name == cronJob.GetName() && (owner.UID == "" || owner.UID == cronJob.GetUID()) {
				jobs = append(jobs, job)
				break
			}
		}
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].GetName() < jobs[j].GetName() })
	return jobs
}

func observedActiveStart(cronJob *unstructured.Unstructured, jobs []*unstructured.Unstructured) (time.Time, string) {
	starts := []time.Time{}
	for _, job := range jobs {
		if raw := job.GetAnnotations()["batch.kubernetes.io/cronjob-scheduled-timestamp"]; raw != "" {
			if parsed, ok := parseObservedTime(raw); ok {
				starts = append(starts, parsed)
				continue
			}
		}
	}
	if len(starts) > 0 {
		start := starts[0]
		for _, candidate := range starts[1:] {
			if candidate.Before(start) {
				start = candidate
			}
		}
		return start, "Job.metadata.annotations.batch.kubernetes.io/cronjob-scheduled-timestamp"
	}
	if raw := cluster.Text(cronJob, "status", "lastScheduleTime"); raw != "" {
		if parsed, ok := parseObservedTime(raw); ok {
			return parsed, "CronJob.status.lastScheduleTime"
		}
	}
	for _, job := range jobs {
		if raw := cluster.Text(job, "status", "startTime"); raw != "" {
			if parsed, ok := parseObservedTime(raw); ok {
				starts = append(starts, parsed)
			}
		}
	}
	if len(starts) > 0 {
		start := starts[0]
		for _, candidate := range starts[1:] {
			if candidate.Before(start) {
				start = candidate
			}
		}
		return start, "Job.status.startTime"
	}
	for _, job := range jobs {
		created := job.GetCreationTimestamp()
		if !created.IsZero() {
			starts = append(starts, created.Time)
		}
	}
	if len(starts) > 0 {
		start := starts[0]
		for _, candidate := range starts[1:] {
			if candidate.Before(start) {
				start = candidate
			}
		}
		return start, "Job.metadata.creationTimestamp (start time unavailable)"
	}
	created := cronJob.GetCreationTimestamp()
	if !created.IsZero() {
		return created.Time, "CronJob.metadata.creationTimestamp (start time unavailable)"
	}
	return time.Time{}, ""
}

func countElapsedCronTicks(schedule, timeZone string, after, now time.Time) (int, bool, error) {
	if strings.HasPrefix(schedule, "TZ=") || strings.HasPrefix(schedule, "CRON_TZ=") {
		return 0, false, fmt.Errorf("time zone prefixes belong in spec.timeZone")
	}
	if timeZone == "" {
		return 0, false, fmt.Errorf("spec.timeZone is unset; controller local time zone is unknown")
	}
	if _, err := time.LoadLocation(timeZone); err != nil {
		return 0, false, err
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	parsed, err := parser.Parse("CRON_TZ=" + timeZone + " " + schedule)
	if err != nil {
		return 0, false, err
	}
	if after.IsZero() || now.Before(after) {
		return 0, false, nil
	}
	count := 0
	for cursor := after; ; {
		next := parsed.Next(cursor)
		if next.IsZero() || next.After(now) {
			return count, false, nil
		}
		count++
		cursor = next
		if count >= maxCronScheduleTicks {
			next = parsed.Next(cursor)
			return count, !next.IsZero() && !next.After(now), nil
		}
	}
}

func cronJobFindings(objects []*unstructured.Unstructured, synced map[string]bool, now time.Time) []Finding {
	if !synced["CronJob"] || !synced["Job"] {
		return nil
	}
	out := []Finding{}
	for _, cronJob := range objects {
		if cronJob.GetKind() != "CronJob" || cronJob.GetDeletionTimestamp() != nil {
			continue
		}
		jobs := activeChildJobs(cronJob, objects)
		if len(jobs) == 0 {
			continue
		}
		policy := cluster.Text(cronJob, "spec", "concurrencyPolicy")
		if policy == "" {
			policy = "Allow"
		}
		if len(jobs) > 1 {
			jobNames := make([]string, 0, min(len(jobs), maxCronJobNames))
			for _, job := range jobs[:min(len(jobs), maxCronJobNames)] {
				jobNames = append(jobNames, job.GetName())
			}
			finding := Finding{
				ID:       cluster.ID("CronJob", cronJob.GetNamespace(), cronJob.GetName()) + "/cronjob_concurrent_runs",
				Code:     "cronjob_concurrent_runs",
				Severity: "warning",
				Title:    "CronJob has multiple active child Jobs",
				Resource: cluster.Summary(cronJob),
				Evidence: Evidence{Field: "Job.status.active", Value: fmt.Sprintf("%d active Jobs owned by this CronJob", len(jobs))},
				Details: []FindingDetail{
					{Field: "spec.concurrencyPolicy", Value: policy},
					{Field: "Active child Jobs", Value: strings.Join(jobNames, ", "), Note: "Names are capped; this reports observed concurrent status, not whether the overlap is harmful."},
				},
				NextSteps: []string{"Review whether concurrent executions match the intended workload behavior.", "For Forbid or Replace, inspect child Job termination and CronJob controller events; multiple active statuses may be transient."},
			}
			out = append(out, finding)
		}
		suspended, _, _ := unstructured.NestedBool(cronJob.Object, "spec", "suspend")
		if policy != "Forbid" || suspended || len(jobs) != 1 {
			continue
		}
		schedule := cluster.Text(cronJob, "spec", "schedule")
		timeZone := cluster.Text(cronJob, "spec", "timeZone")
		start, startField := observedActiveStart(cronJob, jobs)
		elapsed, capped, err := countElapsedCronTicks(schedule, timeZone, start, now)
		if err != nil || elapsed == 0 {
			continue
		}
		value := fmt.Sprintf("%d scheduled time(s) elapsed while the previous Job was active", elapsed)
		if capped {
			value = fmt.Sprintf("at least %d scheduled time(s) elapsed (analysis capped at %d)", elapsed, maxCronScheduleTicks)
		}
		details := []FindingDetail{
			{Field: "spec.schedule", Value: schedule},
			{Field: "spec.timeZone", Value: timeZone},
			{Field: "spec.concurrencyPolicy", Value: policy},
			{Field: startField, Value: start.UTC().Format(time.RFC3339)},
			{Field: "Potential elapsed schedule times", Value: value, Note: "This is a schedule estimate. The controller may catch up later; it does not prove a Job was permanently missed."},
		}
		if deadline, found, _ := unstructured.NestedInt64(cronJob.Object, "spec", "startingDeadlineSeconds"); found {
			details = append(details, FindingDetail{Field: "spec.startingDeadlineSeconds", Value: fmt.Sprintf("%d seconds", deadline), Note: "The controller's catch-up decision also depends on this setting."})
		}
		out = append(out, Finding{
			ID:        cluster.ID("CronJob", cronJob.GetNamespace(), cronJob.GetName()) + "/cronjob_schedule_elapsed",
			Code:      "cronjob_schedule_elapsed",
			Severity:  "warning",
			Title:     "CronJob schedule elapsed while a prior Job is active",
			Resource:  cluster.Summary(cronJob),
			Evidence:  Evidence{Field: "spec.concurrencyPolicy", Value: value + "; subsequent Jobs are suppressed while a Forbid Job remains active"},
			Details:   details,
			NextSteps: []string{"Compare Job duration with the CronJob cadence and inspect recent CronJob events.", "Review startingDeadlineSeconds to understand whether the controller can catch up after the active Job finishes."},
		})
	}
	return out
}
