package evidence

import (
	"encoding/json"
	"errors"
	"math"
	"time"
)

const DefaultMaxAge = 2 * time.Minute

type AssessmentPolicy struct {
	MaxAge time.Duration
	// Zero assesses the record at its server terminal time, for deterministic
	// offline results. An explicit later time checks whether a capture aged out.
	At time.Time
}

type Assessment struct {
	At            time.Time        `json:"at"`
	MaxAgeSeconds float64          `json:"maxAgeSeconds"`
	Items         []AssessmentItem `json:"items"`
	Conflicts     []Conflict       `json:"conflicts"`
	Notice        string           `json:"notice"`
}

type AssessmentItem struct {
	EvidenceID            string     `json:"evidenceId"`
	CollectionState       string     `json:"collectionState"`
	CollectionAgeSeconds  *float64   `json:"collectionAgeSeconds,omitempty"`
	ObservationState      string     `json:"observationState"`
	ObservationAgeSeconds *float64   `json:"observationAgeSeconds,omitempty"`
	WindowStart           *time.Time `json:"windowStart,omitempty"`
	WindowEnd             *time.Time `json:"windowEnd,omitempty"`
	Availability          string     `json:"availability"`
	RevalidationRequired  bool       `json:"revalidationRequired"`
	Reasons               []string   `json:"reasons"`
}

// Conflict records incompatible identity/version/status observations. Neither
// the last array entry nor a numerically greater resource version is a winner.
type Conflict struct {
	Code        string   `json:"code"`
	TargetID    string   `json:"targetId"`
	EvidenceIDs []string `json:"evidenceIds"`
	Message     string   `json:"message"`
}

func Assess(b Bundle, policy AssessmentPolicy) (Assessment, error) {
	if err := b.Validate(); err != nil {
		return Assessment{}, err
	}
	if policy.MaxAge <= 0 {
		return Assessment{}, errors.New("max age must be positive")
	}
	at := policy.At
	if at.IsZero() {
		at = b.FinishedAt
	}
	if at.Before(b.FinishedAt) {
		return Assessment{}, errors.New("assessment time must not precede run completion")
	}
	r := Assessment{At: at.UTC(), MaxAgeSeconds: policy.MaxAge.Seconds(), Items: []AssessmentItem{}, Conflicts: []Conflict{},
		Notice: "Collection age and source observation age are separate. Recent collection does not prove cache freshness. Missing observation time remains unknown. Changed versions require review, not an ordering inference. Revalidation must use authorized tools and the approved resource UID; no reads are performed by this assessment."}
	statuses := make([]string, len(b.Evidence))
	for i, e := range b.Evidence {
		item := AssessmentItem{EvidenceID: e.ID, ObservationState: "unknown", Availability: "unknown", Reasons: []string{}}
		age := at.Sub(e.CollectedAt).Seconds()
		item.CollectionAgeSeconds = &age
		item.CollectionState = ageState(age, policy.MaxAge.Seconds())
		if e.CollectedAt.After(b.FinishedAt) {
			item.CollectionState = "invalid"
		}
		if item.CollectionState != "recent" {
			item.RevalidationRequired = true
			item.Reasons = append(item.Reasons, "collection_"+item.CollectionState)
		}
		if e.UID == "" || e.Version == "" {
			item.Reasons = append(item.Reasons, "target_identity_incomplete")
			item.RevalidationRequired = true
		}
		if e.Source == "" {
			item.Reasons = append(item.Reasons, "source_unknown")
		}
		if e.Observation == nil {
			item.Reasons = append(item.Reasons, "observation_time_unknown")
		} else {
			o := e.Observation
			if o.ObservedAt.IsZero() || o.ObservedAt.After(e.CollectedAt) || o.Basis == "" || math.IsNaN(o.WindowSeconds) || math.IsInf(o.WindowSeconds, 0) || o.WindowSeconds < 0 || o.Basis == "metrics-sample" && o.WindowSeconds == 0 || o.WindowSeconds >= float64(math.MaxInt64)/float64(time.Second) {
				item.ObservationState = "invalid"
				item.Reasons = append(item.Reasons, "observation_timing_invalid")
				item.RevalidationRequired = true
			} else {
				age := at.Sub(o.ObservedAt).Seconds()
				item.ObservationAgeSeconds = &age
				item.ObservationState = ageState(age, policy.MaxAge.Seconds())
				if item.ObservationState != "recent" {
					item.Reasons = append(item.Reasons, "observation_"+item.ObservationState)
					item.RevalidationRequired = true
				}
				if o.WindowSeconds > 0 {
					start, end := o.ObservedAt.Add(-time.Duration(o.WindowSeconds*float64(time.Second))), o.ObservedAt
					if start.Year() < 1 || start.Year() > 9999 {
						item.ObservationState = "invalid"
						item.Reasons = append(item.Reasons, "observation_window_invalid")
						item.RevalidationRequired = true
					} else {
						item.WindowStart, item.WindowEnd = &start, &end
					}
				}
			}
		}
		var data struct {
			Status   string `json:"status"`
			Resource struct {
				Status string `json:"status"`
			} `json:"resource"`
		}
		if json.Unmarshal(e.Data, &data) == nil {
			switch data.Status {
			case "unavailable", "disabled", "not_applicable", "truncated", "partial", "stale":
				item.Availability = data.Status
				item.Reasons = append(item.Reasons, "tool_"+data.Status)
				item.RevalidationRequired = data.Status != "not_applicable" || item.RevalidationRequired
			case "available":
				item.Availability = "available"
			}
			if e.Tool == "resource_status" && (data.Status == "" || data.Status == "available") {
				statuses[i] = data.Resource.Status
				if statuses[i] != "" {
					item.Availability = "available"
				}
			}
		}
		r.Items = append(r.Items, item)
	}
	for i, left := range b.Evidence {
		for j := i + 1; j < len(b.Evidence); j++ {
			right := b.Evidence[j]
			if left.Target != right.Target || left.Target.Kind == "" || left.Target.Name == "" || left.UID == "" || right.UID == "" {
				continue
			}
			code, message := "", ""
			switch {
			case left.UID != right.UID:
				code, message = "target_recreated", "The same target name has different UIDs. Do not combine the objects; review the scope before fetching the replacement."
			case left.Version != "" && right.Version != "" && left.Version != right.Version:
				code, message = "resource_version_changed", "The target has different opaque resource versions. Revalidate before combining observations; a version change alone does not establish a status contradiction."
			case left.Version != "" && left.Version == right.Version && statuses[i] != "" && statuses[j] != "" && statuses[i] != statuses[j]:
				code, message = "status_conflict", "The same target UID and version have conflicting status summaries. Inspect the evidence sources before using either summary."
			}
			if code != "" {
				r.Conflicts = append(r.Conflicts, Conflict{Code: code, TargetID: left.Target.ID(), EvidenceIDs: []string{left.ID, right.ID}, Message: message})
				for _, index := range []int{i, j} {
					r.Items[index].RevalidationRequired = true
					r.Items[index].Reasons = appendUnique(r.Items[index].Reasons, code)
				}
			}
		}
	}
	return r, nil
}

func ageState(age, maxAge float64) string {
	if age < 0 {
		return "invalid"
	}
	if age > maxAge {
		return "stale"
	}
	return "recent"
}

func appendUnique(values []string, value string) []string {
	for _, item := range values {
		if item == value {
			return values
		}
	}
	return append(values, value)
}
