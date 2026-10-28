package cluster

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
)

const maxEventIDsPerGroup = 5

type eventGroupKey struct {
	namespace string
	resource  string
	typeName  string
	reason    string
}

// CorrelateEvents groups repeated events for the same object and reason within
// a fixed window. It preserves event identifiers for inspection and caps the
// retained identifier list for each group.
func CorrelateEvents(events []inventory.Event, window time.Duration) []inventory.EventGroup {
	if window <= 0 {
		window = 10 * time.Minute
	}
	ordered := append([]inventory.Event(nil), events...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Time > ordered[j].Time })
	groups := []inventory.EventGroup{}
	groupTimes := []time.Time{}
	byKey := map[eventGroupKey][]int{}
	for _, event := range ordered {
		seenAt, err := time.Parse(time.RFC3339Nano, event.Time)
		key := eventGroupKey{namespace: event.Namespace, resource: event.ResourceID, typeName: event.Type, reason: event.Reason}
		count := event.Count
		if count < 1 {
			count = 1
		}
		firstSeen := event.FirstSeen
		if _, firstErr := time.Parse(time.RFC3339Nano, firstSeen); firstErr != nil {
			firstSeen = event.Time
		}
		groupIndex := -1
		if err == nil {
			indices := byKey[key]
			if len(indices) > 0 {
				candidate := indices[len(indices)-1]
				if groupTimes[candidate].Sub(seenAt) <= window {
					groupIndex = candidate
				}
			}
		}
		if groupIndex < 0 {
			id := event.ID
			if id == "" {
				sum := sha256.Sum256([]byte(event.Namespace + "\x00" + event.ResourceID + "\x00" + event.Type + "\x00" + event.Reason + "\x00" + event.Time))
				id = hex.EncodeToString(sum[:12])
			}
			groups = append(groups, inventory.EventGroup{ID: id, Namespace: event.Namespace, ResourceID: event.ResourceID, Type: event.Type, Reason: event.Reason, Message: event.Message, FirstSeen: firstSeen, LastSeen: event.Time, Count: count, EventIDs: []string{}, Truncated: false})
			groupTimes = append(groupTimes, seenAt)
			groupIndex = len(groups) - 1
			if err == nil {
				byKey[key] = append(byKey[key], groupIndex)
			} else {
				key.reason += "\x00" + event.ID + "\x00" + event.Time
				byKey[key] = append(byKey[key], groupIndex)
			}
		} else {
			group := &groups[groupIndex]
			group.Count += count
			if earlier(firstSeen, group.FirstSeen) {
				group.FirstSeen = firstSeen
			}
		}
		if event.ID != "" {
			group := &groups[groupIndex]
			if len(group.EventIDs) < maxEventIDsPerGroup {
				group.EventIDs = append(group.EventIDs, event.ID)
			} else {
				group.Truncated = true
			}
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].LastSeen != groups[j].LastSeen {
			return groups[i].LastSeen > groups[j].LastSeen
		}
		return groups[i].ID < groups[j].ID
	})
	return groups
}

func earlier(candidate, current string) bool {
	a, errA := time.Parse(time.RFC3339Nano, candidate)
	b, errB := time.Parse(time.RFC3339Nano, current)
	return errA == nil && (errB != nil || a.Before(b))
}
