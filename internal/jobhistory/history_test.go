package jobhistory

import (
	"fmt"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func object(raw string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	if err := u.UnmarshalJSON([]byte(raw)); err != nil {
		panic(err)
	}
	return u
}

func TestBuildShowsRecentJobStatusAndVerifiesCronJobOwner(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	cron := object(`{"kind":"CronJob","metadata":{"name":"nightly","namespace":"apps","uid":"cron-uid"}}`)
	job := object(`{"kind":"Job","metadata":{"name":"nightly-1","namespace":"apps","uid":"job-uid","ownerReferences":[{"kind":"CronJob","name":"nightly","uid":"cron-uid"}]},"spec":{"backoffLimit":2},"status":{"failed":3,"active":1,"startTime":"2026-10-28T11:00:00Z"}}`)
	job.SetCreationTimestamp(metav1.NewTime(now))
	stale := object(`{"kind":"Job","metadata":{"name":"stale","namespace":"apps","ownerReferences":[{"kind":"CronJob","name":"nightly","uid":"old-uid"}]},"status":{"failed":1}}`)
	stale.SetCreationTimestamp(metav1.NewTime(now.Add(-time.Minute)))
	result := Build([]*unstructured.Unstructured{cron, job, stale}, map[string]bool{"Job": true, "CronJob": true})
	if result.Partial || result.Total != 2 || len(result.Items) != 2 || result.Items[0].Resource.Name != "nightly-1" {
		t.Fatalf("unexpected Job history result: %+v", result)
	}
	if result.Items[0].CronJob != "nightly" || !result.Items[0].BackoffLimitReached || result.Items[0].BackoffLimitDefault || result.Items[0].Failed != 3 || result.Items[0].StartedAt != "2026-10-28T11:00:00Z" {
		t.Fatalf("Job status or CronJob owner was not represented: %+v", result.Items[0])
	}
	if result.Items[1].CronJob != "" || result.Items[1].BackoffLimit != 6 || !result.Items[1].BackoffLimitDefault || result.Items[1].BackoffLimitReached {
		t.Fatalf("stale owner UID or default backoff limit handled incorrectly: %+v", result.Items[1])
	}
}

func TestBackoffLimitBoundary(t *testing.T) {
	for _, tc := range []struct {
		failed, limit int64
		reached       bool
	}{
		{0, 0, false},
		{1, 0, true},
		{1, 1, false},
		{2, 1, true},
		{2, 2, false},
		{3, 2, true},
	} {
		job := object(fmt.Sprintf(`{"kind":"Job","metadata":{"name":"job","namespace":"apps"},"spec":{"backoffLimit":%d},"status":{"failed":%d}}`, tc.limit, tc.failed))
		result := Build([]*unstructured.Unstructured{job}, map[string]bool{"Job": true, "CronJob": true})
		if result.Items[0].BackoffLimitReached != tc.reached {
			t.Fatalf("failed=%d limit=%d: got reached=%t want %t", tc.failed, tc.limit, result.Items[0].BackoffLimitReached, tc.reached)
		}
	}
}

func TestBuildBoundsHistoryToMostRecentJobs(t *testing.T) {
	objects := make([]*unstructured.Unstructured, 0, maxRecentJobs+5)
	base := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	for i := 0; i < maxRecentJobs+5; i++ {
		job := object(fmt.Sprintf(`{"kind":"Job","metadata":{"name":"job-%03d","namespace":"apps"}}`, i))
		job.SetCreationTimestamp(metav1.NewTime(base.Add(time.Duration(i) * time.Minute)))
		objects = append(objects, job)
	}
	result := Build(objects, map[string]bool{"Job": true, "CronJob": true})
	if !result.Truncated || result.Total != maxRecentJobs+5 || len(result.Items) != maxRecentJobs || result.Items[0].Resource.Name != "job-054" {
		t.Fatalf("Job history was not bounded and ordered newest first: %+v", result)
	}
}
