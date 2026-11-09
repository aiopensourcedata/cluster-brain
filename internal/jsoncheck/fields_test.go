package jsoncheck

import (
	"reflect"
	"testing"
)

type embedded struct {
	Name string `json:"name"`
}

type withPointer struct {
	*embedded
	Age int `json:"age"`
}

func TestFieldsHandlesPointerAnonymousStructs(t *testing.T) {
	typ := reflect.TypeOf(withPointer{})
	if !Fields([]byte(`{"name":"example","age":1}`), typ) {
		t.Fatal("known pointer-embedded fields rejected")
	}
	if Fields([]byte(`{"unknown":true}`), typ) {
		t.Fatal("unknown field accepted")
	}
}

func TestUniqueRejectsDuplicateAndTrailingContent(t *testing.T) {
	if Unique([]byte(`{"a":1,"a":2}`), 8) == nil {
		t.Fatal("duplicate key accepted")
	}
	if Unique([]byte(`{} {}`), 8) == nil {
		t.Fatal("trailing content accepted")
	}
	if Unique([]byte(`{"a":{"b":1}}`), 8) != nil {
		t.Fatal("valid nested object rejected")
	}
}
