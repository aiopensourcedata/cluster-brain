// Package diagnosis defines model interpretations, separate from tool evidence.
// Validation checks shape and reference integrity, not semantic correctness.
package diagnosis

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

const SchemaVersion = "cluster-brain/diagnosis/v1"
const MaxBytes = 16 << 10
const ValidationNotice = "Structured fields and evidence references were checked; claim accuracy and causal explanations have not been independently verified. Suggested checks were not executed."

type Answer struct {
	SchemaVersion    string        `json:"schemaVersion"`
	Disposition      string        `json:"disposition"`
	AbstentionReason string        `json:"abstentionReason,omitempty"`
	Observations     []Observation `json:"observations"`
	PossibleCauses   []Cause       `json:"possibleCauses"`
	Uncertainty      []string      `json:"uncertainty"`
	NextChecks       []NextCheck   `json:"nextChecks"`
}
type Observation struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	EvidenceIDs []string `json:"evidenceIds"`
}
type Cause struct {
	ID                     string   `json:"id"`
	Text                   string   `json:"text"`
	SupportingEvidenceIDs  []string `json:"supportingEvidenceIds"`
	ConflictingEvidenceIDs []string `json:"conflictingEvidenceIds"`
	Uncertainty            string   `json:"uncertainty"`
}
type NextCheck struct {
	Text             string   `json:"text"`
	EvidenceIDs      []string `json:"evidenceIds"`
	ScopeRequirement string   `json:"scopeRequirement"`
}

var observationID = regexp.MustCompile(`^O[1-9][0-9]{0,7}$`)
var causeID = regexp.MustCompile(`^C[1-9][0-9]{0,7}$`)
var inlineCitation = regexp.MustCompile(`\[E[0-9]+\]`)

func Decode(raw []byte, evidence []tools.Evidence, known ...string) (Answer, error) {
	var answer Answer
	if len(raw) > MaxBytes || uniqueKeys(raw) != nil {
		return answer, errors.New("structured diagnosis is invalid, ambiguous, or oversized JSON")
	}
	if !exactFields(raw) {
		return answer, errors.New("structured diagnosis has invalid or unknown fields")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&answer) != nil {
		return Answer{}, errors.New("structured diagnosis has invalid or unknown fields")
	}
	if err := answer.Validate(evidence); err != nil {
		return Answer{}, err
	}
	// Redact decoded string fields; redacting raw JSON could corrupt its grammar.
	answer.AbstentionReason = sanitize.Text(answer.AbstentionReason, known...)
	for i := range answer.Observations {
		answer.Observations[i].Text = sanitize.Text(answer.Observations[i].Text, known...)
	}
	for i := range answer.PossibleCauses {
		answer.PossibleCauses[i].Text = sanitize.Text(answer.PossibleCauses[i].Text, known...)
		answer.PossibleCauses[i].Uncertainty = sanitize.Text(answer.PossibleCauses[i].Uncertainty, known...)
	}
	for i := range answer.Uncertainty {
		answer.Uncertainty[i] = sanitize.Text(answer.Uncertainty[i], known...)
	}
	for i := range answer.NextChecks {
		answer.NextChecks[i].Text = sanitize.Text(answer.NextChecks[i].Text, known...)
	}
	if err := answer.Validate(evidence); err != nil {
		return Answer{}, err
	}
	return answer, nil
}

func (a Answer) Validate(evidence []tools.Evidence) error {
	if a.SchemaVersion != SchemaVersion {
		return errors.New("unsupported diagnosis schema")
	}
	if a.Observations == nil || a.PossibleCauses == nil || a.Uncertainty == nil || a.NextChecks == nil || len(a.Observations) > 8 || len(a.PossibleCauses) > 5 || len(a.Uncertainty) < 1 || len(a.Uncertainty) > 8 || len(a.NextChecks) > 8 {
		return errors.New("diagnosis requires bounded observation, cause, uncertainty, and next-check arrays")
	}
	switch a.Disposition {
	case "assessment":
		if len(a.Observations) == 0 {
			return errors.New("assessment requires at least one evidence-backed observation")
		}
		if a.AbstentionReason != "" {
			return errors.New("assessment must omit abstentionReason; record limitations in uncertainty")
		}
	case "abstained":
		if !validText(a.AbstentionReason) || len(a.PossibleCauses) != 0 {
			return errors.New("abstention requires a reason and no possible causes")
		}
	default:
		return errors.New("unknown diagnosis disposition")
	}
	known, usable := map[string]bool{}, map[string]bool{}
	for _, entry := range evidence {
		known[entry.ID] = true
		var state struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(entry.Data, &state)
		usable[entry.ID] = entry.Tool != "collection_limits" && state.Status != "unavailable" && state.Status != "disabled" && state.Status != "truncated" && state.Status != "not_applicable"
	}
	ids := map[string]bool{}
	for _, o := range a.Observations {
		if !observationID.MatchString(o.ID) || ids[o.ID] || !validText(o.Text) || !validRefs(o.EvidenceIDs, known, 1) {
			return errors.New("invalid observation or evidence references")
		}
		ids[o.ID] = true
	}
	for _, c := range a.PossibleCauses {
		if !causeID.MatchString(c.ID) || ids[c.ID] || !validText(c.Text) || !validText(c.Uncertainty) || !validRefs(c.SupportingEvidenceIDs, usable, 1) || !validRefs(c.ConflictingEvidenceIDs, usable, 0) {
			return errors.New("invalid possible cause or unavailable support/conflicting evidence")
		}
		for _, support := range c.SupportingEvidenceIDs {
			for _, conflict := range c.ConflictingEvidenceIDs {
				if support == conflict {
					return errors.New("support and conflicting references must not overlap")
				}
			}
		}
		ids[c.ID] = true
	}
	for _, u := range a.Uncertainty {
		if !validText(u) {
			return errors.New("invalid uncertainty text")
		}
	}
	for _, check := range a.NextChecks {
		if !validText(check.Text) || !validRefs(check.EvidenceIDs, known, 0) || (check.ScopeRequirement != "current" && check.ScopeRequirement != "additional" && check.ScopeRequirement != "unknown") {
			return errors.New("invalid suggested next check")
		}
	}
	raw, err := json.Marshal(a)
	if err != nil || len(raw) > MaxBytes || len(a.Render()) > MaxBytes {
		return errors.New("structured diagnosis exceeds output bounds")
	}
	return nil
}

func validText(text string) bool {
	return strings.TrimSpace(text) != "" && len(text) <= 512 && !inlineCitation.MatchString(text)
}
func validRefs(refs []string, known map[string]bool, min int) bool {
	if refs == nil || len(refs) < min || len(refs) > 8 {
		return false
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		if !known[ref] || seen[ref] {
			return false
		}
		seen[ref] = true
	}
	return true
}

// Reject duplicate keys, trailing documents, and excessive nesting before typed
// decoding. Error messages never contain model text or attacker-controlled keys.
func uniqueKeys(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	var value func(int) error
	value = func(depth int) error {
		if depth > 16 {
			return errors.New("nesting limit")
		}
		token, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				key, err := d.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return errors.New("duplicate key")
				}
				seen[name] = true
			}
			if err := value(depth + 1); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing content")
	}
	return nil
}
