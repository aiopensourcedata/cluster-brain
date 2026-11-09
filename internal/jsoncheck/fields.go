package jsoncheck

import (
	"encoding/json"
	"reflect"
	"strings"
)

// Fields checks exact top-level JSON tag names, including embedded structs.
// Domain decoders still validate field types and nested contracts separately.
func Fields(raw []byte, t reflect.Type) bool {
	names := map[string]bool{}
	var fields func(reflect.Type)
	fields = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if f.Anonymous {
				fields(f.Type)
				continue
			}
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name != "" && name != "-" {
				names[name] = true
			}
		}
	}
	fields(t)
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || object == nil {
		return false
	}
	for name := range object {
		if !names[name] {
			return false
		}
	}
	return true
}
