package evidence

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func TestAssessmentSeparatesCollectionAndObservationAges(t *testing.T) {
	b := fixture()
	b.FinishedAt = b.Run.StartedAt.Add(10 * time.Minute)
	b.Evidence[0].CollectedAt = b.FinishedAt.Add(-time.Second)
	b.Evidence[0].Observation = &tools.ObservationTime{ObservedAt: b.FinishedAt.Add(-5 * time.Minute), WindowSeconds: 30, Basis: "metrics-sample"}
	r, err := Assess(b, AssessmentPolicy{MaxAge: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	i := r.Items[0]
	if i.CollectionState != "recent" || i.ObservationState != "stale" || !i.RevalidationRequired {
		t.Fatal(i)
	}
	if *i.CollectionAgeSeconds != 1 || *i.ObservationAgeSeconds != 300 || i.WindowEnd.Sub(*i.WindowStart) != 30*time.Second {
		t.Fatal(i)
	}
	if i.WindowEnd.Equal(b.Evidence[0].CollectedAt) {
		t.Fatal("used collection time as sample time")
	}
}

func TestAssessmentMissingObservationIsUnknownEvenForRecentCollection(t *testing.T) {
	b := fixture()
	r, err := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
	if err != nil {
		t.Fatal(err)
	}
	i := r.Items[0]
	if i.CollectionState != "recent" || i.ObservationState != "unknown" || i.ObservationAgeSeconds != nil || i.WindowStart != nil || i.RevalidationRequired {
		t.Fatal(i)
	}
	if !reflect.DeepEqual(i.Reasons, []string{"observation_time_unknown"}) {
		t.Fatal(i.Reasons)
	}
}

func TestAssessmentBoundaryAndExplicitClock(t *testing.T) {
	b := fixture()
	b.Evidence[0].CollectedAt = b.FinishedAt.Add(-DefaultMaxAge)
	r, err := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
	if err != nil || r.Items[0].CollectionState != "recent" {
		t.Fatal(r, err)
	}
	r, err = Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge, At: b.FinishedAt.Add(time.Nanosecond)})
	if err != nil || r.Items[0].CollectionState != "stale" {
		t.Fatal(r, err)
	}
	for _, policy := range []AssessmentPolicy{{MaxAge: 0}, {MaxAge: -1}, {MaxAge: DefaultMaxAge, At: b.FinishedAt.Add(-time.Second)}} {
		if _, err := Assess(b, policy); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
	// A later inspection must not hide a collection timestamp after completion.
	b.Evidence[0].CollectedAt = b.FinishedAt.Add(time.Second)
	r, err = Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge, At: b.FinishedAt.Add(time.Minute)})
	if err != nil || r.Items[0].CollectionState != "invalid" {
		t.Fatal(r, err)
	}
}

func TestAssessmentInvalidSourceTiming(t *testing.T) {
	for _, o := range []tools.ObservationTime{
		{},
		{ObservedAt: fixture().FinishedAt, Basis: "metrics-sample"},
		{ObservedAt: fixture().Run.StartedAt, WindowSeconds: -1, Basis: "metrics-sample"},
		{ObservedAt: fixture().Run.StartedAt, WindowSeconds: math.Inf(1), Basis: "metrics-sample"},
		{ObservedAt: fixture().Run.StartedAt, WindowSeconds: math.NaN(), Basis: "metrics-sample"},
		{ObservedAt: fixture().Run.StartedAt, WindowSeconds: 1e20, Basis: "metrics-sample"},
		{ObservedAt: fixture().Run.StartedAt},
		{ObservedAt: fixture().Run.StartedAt, Basis: "metrics-sample"},
		{ObservedAt: time.Date(1, 1, 1, 0, 0, 1, 0, time.UTC), WindowSeconds: 10, Basis: "metrics-sample"},
	} {
		b := fixture()
		b.Evidence[0].Observation = &o
		r, err := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
		if err != nil || r.Items[0].ObservationState != "invalid" || !r.Items[0].RevalidationRequired {
			t.Fatal(o, r, err)
		}
	}
}

func TestAssessmentIdentityVersionAndStatusConflicts(t *testing.T) {
	for _, tc := range []struct{ name, uid, version, status, want string }{
		{"recreated", "different-uid", "opaque-v", "Ready", "target_recreated"},
		{"version changed", "pod-uid", "0-not-a-time", "Ready", "resource_version_changed"},
		{"same version conflicting status", "pod-uid", "opaque-v", "Ready", "status_conflict"},
		{"consistent", "pod-uid", "opaque-v", "Pending", ""},
		{"missing uid", "", "opaque-v", "Ready", ""},
		{"missing version", "pod-uid", "", "Ready", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := fixture()
			e := b.Evidence[0]
			e.ID, e.UID, e.Version = "E2", tc.uid, tc.version
			e.Data = json.RawMessage(`{"resource":{"status":"` + tc.status + `"}}`)
			b.Evidence = append(b.Evidence, e)
			r, err := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(r.Conflicts) != 0 {
					t.Fatal(r)
				}
				return
			}
			if len(r.Conflicts) != 1 || r.Conflicts[0].Code != tc.want || !reflect.DeepEqual(r.Conflicts[0].EvidenceIDs, []string{"E1", "E2"}) || !r.Items[0].RevalidationRequired || !r.Items[1].RevalidationRequired {
				t.Fatal(r)
			}
			before, _ := json.Marshal(b)
			r2, _ := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
			after, _ := json.Marshal(b)
			if !reflect.DeepEqual(r, r2) || string(before) != string(after) {
				t.Fatal("assessment mutated evidence or was nondeterministic")
			}
		})
	}
}

func TestAssessmentDoesNotCompareDifferentTargetsOrGuessMissingEvidence(t *testing.T) {
	b := fixture()
	for index, status := range []string{"unavailable", "disabled", "truncated", "not_applicable", "partial", "stale"} {
		e := b.Evidence[0]
		e.ID = "E" + string(rune('2'+index))
		e.Target.Name = status
		e.UID = "another-uid"
		e.Data = json.RawMessage(`{"status":"` + status + `"}`)
		b.Evidence = append(b.Evidence, e)
	}
	r, err := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
	if err != nil || len(r.Conflicts) != 0 {
		t.Fatal(r, err)
	}
	for _, item := range r.Items[1:] {
		if item.Availability == "unknown" || item.Availability == "available" {
			t.Fatal(item)
		}
		if item.Availability != "not_applicable" && !item.RevalidationRequired {
			t.Fatal(item)
		}
	}
}

func TestUnavailableResultDoesNotSupplyAStatusObservation(t *testing.T) {
	b := fixture()
	e := b.Evidence[0]
	e.ID = "E2"
	e.Data = json.RawMessage(`{"status":"unavailable","resource":{"status":"Ready"}}`)
	b.Evidence = append(b.Evidence, e)
	r, err := Assess(b, AssessmentPolicy{MaxAge: DefaultMaxAge})
	if err != nil || len(r.Conflicts) != 0 || r.Items[1].Availability != "unavailable" {
		t.Fatal(r, err)
	}
}
