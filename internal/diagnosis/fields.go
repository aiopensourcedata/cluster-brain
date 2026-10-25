package diagnosis

import "encoding/json"

// encoding/json matches field names case-insensitively. Check exact public names
// separately so differently cased aliases cannot override a validated field.
func exactFields(raw []byte) bool {
	object, ok := fields(raw, "schemaVersion", "disposition", "abstentionReason", "observations", "possibleCauses", "uncertainty", "nextChecks")
	if !ok {
		return false
	}
	for _, group := range []struct {
		name string
		keys []string
	}{
		{"observations", []string{"id", "text", "evidenceIds"}},
		{"possibleCauses", []string{"id", "text", "supportingEvidenceIds", "conflictingEvidenceIds", "uncertainty"}},
		{"nextChecks", []string{"text", "evidenceIds", "scopeRequirement"}},
	} {
		value, present := object[group.name]
		if !present {
			continue
		} // Required arrays are checked by Answer.Validate.
		var items []json.RawMessage
		if json.Unmarshal(value, &items) != nil {
			return false
		}
		for _, item := range items {
			if _, ok := fields(item, group.keys...); !ok {
				return false
			}
		}
	}
	return true
}

func fields(raw []byte, names ...string) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		return nil, false
	}
	for key := range object {
		allowed := false
		for _, name := range names {
			allowed = allowed || key == name
		}
		if !allowed {
			return nil, false
		}
	}
	return object, true
}
