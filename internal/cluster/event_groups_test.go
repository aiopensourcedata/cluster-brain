package cluster

import (
	"fmt"
	"testing"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
)

func TestCorrelateEventsByResourceReasonAndTimeWindow(t *testing.T) {
	base, _ := time.Parse(time.RFC3339, "2026-10-28T12:10:00Z")
	event := func(id, reason, resource string, offset time.Duration, count int64) inventory.Event {
		at := base.Add(-offset).Format(time.RFC3339)
		return inventory.Event{ID: id, Namespace: "team", ResourceID: resource, Type: "Warning", Reason: reason, Message: id, Time: at, FirstSeen: at, Count: count}
	}
	events := []inventory.Event{
		event("event-1", "FailedScheduling", "Pod/team/web", 0, 2),
		event("event-2", "FailedScheduling", "Pod/team/web", 6*time.Minute, 1),
		event("event-3", "FailedScheduling", "Pod/team/web", 11*time.Minute, 1),
		event("event-4", "BackOff", "Pod/team/web", time.Minute, 1),
		event("event-5", "FailedScheduling", "Pod/team/other", time.Minute, 1),
	}
	groups := CorrelateEvents(events, 10*time.Minute)
	if len(groups) != 4 {
		t.Fatalf("unexpected event groups: %+v", groups)
	}
	var repeated inventory.EventGroup
	for _, group := range groups {
		if group.ResourceID == "Pod/team/web" && group.Reason == "FailedScheduling" && group.LastSeen == base.Format(time.RFC3339) {
			repeated = group
		}
	}
	if repeated.ID != "event-1" || repeated.Count != 3 || repeated.FirstSeen != base.Add(-6*time.Minute).Format(time.RFC3339) || len(repeated.EventIDs) != 2 {
		t.Fatalf("repeated warning group lost evidence: %+v", repeated)
	}
}

func TestCorrelateEventsCapsRetainedEventIDs(t *testing.T) {
	base := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	events := make([]inventory.Event, 0, 8)
	for i := 0; i < 8; i++ {
		at := base.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
		events = append(events, inventory.Event{ID: fmt.Sprintf("event-%d", i), Namespace: "team", ResourceID: "Pod/team/web", Type: "Warning", Reason: "BackOff", Message: "repeated", Time: at, FirstSeen: at, Count: 1})
	}
	groups := CorrelateEvents(events, 10*time.Minute)
	if len(groups) != 1 || groups[0].Count != 8 || len(groups[0].EventIDs) != maxEventIDsPerGroup || !groups[0].Truncated {
		t.Fatalf("event group bounds were not applied: %+v", groups)
	}
}
