package diagnosis

import (
	"bytes"
	"encoding/json"
	"errors"
)

// ShapeDiagnostic contains only platform-owned paths and JSON type categories.
// Unknown model keys, values and array indexes are deliberately never retained.
type ShapeDiagnostic struct {
	Code     string `json:"code"`
	Path     string `json:"path"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
}

type shapeError struct{ diagnostic ShapeDiagnostic }

func (e *shapeError) Error() string {
	d := e.diagnostic
	if d.Code == "unknown_field" {
		return "structured diagnosis contains an unknown field in " + d.Path
	}
	return "structured diagnosis type mismatch at " + d.Path + ": expected " + d.Expected + ", got " + d.Actual
}

func ShapeDetails(err error) *ShapeDiagnostic {
	var e *shapeError
	if !errors.As(err, &e) || !e.diagnostic.Valid() {
		return nil
	}
	d := e.diagnostic
	return &d
}

type fieldSpec struct{ name, kind string }

var objectFields = map[string][]fieldSpec{
	"$":                  {{"schemaVersion", "string"}, {"disposition", "string"}, {"abstentionReason", "string"}, {"observations", "array"}, {"possibleCauses", "array"}, {"uncertainty", "array"}, {"nextChecks", "array"}},
	"$.observations[]":   {{"id", "string"}, {"text", "string"}, {"evidenceIds", "array"}},
	"$.possibleCauses[]": {{"id", "string"}, {"text", "string"}, {"supportingEvidenceIds", "array"}, {"conflictingEvidenceIds", "array"}, {"uncertainty", "string"}},
	"$.nextChecks[]":     {{"text", "string"}, {"evidenceIds", "array"}, {"scopeRequirement", "string"}},
}

func expectedKind(path string) string {
	if _, ok := objectFields[path]; ok {
		return "object"
	}
	for parent, fields := range objectFields {
		for _, f := range fields {
			field := parent + "." + f.name
			if path == field {
				return f.kind
			}
			if f.kind == "array" && path == field+"[]" {
				return "string"
			} // object arrays handled above
		}
	}
	return ""
}

func (d ShapeDiagnostic) Valid() bool {
	if d.Code == "unknown_field" {
		_, ok := objectFields[d.Path]
		return ok && d.Expected == "" && d.Actual == ""
	}
	if d.Code != "type_mismatch" || expectedKind(d.Path) != d.Expected || d.Expected == "" || d.Expected == d.Actual {
		return false
	}
	switch d.Actual {
	case "object", "array", "string", "number", "boolean", "null":
		return true
	}
	return false
}

func jsonKind(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "null"
	}
	switch raw[0] {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "boolean"
	case 'n':
		return "null"
	default:
		return "number"
	}
}

// checkShape follows only known schema fields, after bounded unique JSON checks.
// It never includes an untrusted key in a path or an encoding/json error.
func checkShape(raw []byte, path, expected string) error {
	actual := jsonKind(raw)
	if actual != expected {
		return &shapeError{ShapeDiagnostic{Code: "type_mismatch", Path: path, Expected: expected, Actual: actual}}
	}
	switch expected {
	case "object":
		var object map[string]json.RawMessage
		_ = json.Unmarshal(raw, &object)
		fields := objectFields[path]
		for key := range object {
			known := false
			for _, f := range fields {
				known = known || key == f.name
			}
			if !known {
				return &shapeError{ShapeDiagnostic{Code: "unknown_field", Path: path}}
			}
		}
		for _, f := range fields {
			if value, present := object[f.name]; present {
				if err := checkShape(value, path+"."+f.name, f.kind); err != nil {
					return err
				}
			}
		}
	case "array":
		var items []json.RawMessage
		_ = json.Unmarshal(raw, &items)
		itemPath := path + "[]"
		for _, item := range items {
			if err := checkShape(item, itemPath, expectedKind(itemPath)); err != nil {
				return err
			}
		}
	}
	return nil
}
