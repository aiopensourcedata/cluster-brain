package crdbrowser

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func crd(name string, schema map[string]interface{}) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"kind":     "CustomResourceDefinition",
		"metadata": map[string]interface{}{"name": name},
		"spec": map[string]interface{}{
			"group":    "example.test",
			"scope":    "Namespaced",
			"names":    map[string]interface{}{"plural": "widgets", "kind": "Widget"},
			"versions": []interface{}{map[string]interface{}{"name": "v1", "served": true, "storage": true, "schema": map[string]interface{}{"openAPIV3Schema": schema}}},
		},
		"status": map[string]interface{}{"conditions": []interface{}{map[string]interface{}{"type": "Established", "status": "True"}}},
	}}
}

func TestBuildReturnsBoundedStructuralSchemaWithoutSchemaTextOrDefaults(t *testing.T) {
	definition := crd("widgets.example.test", map[string]interface{}{
		"type":        "object",
		"description": "SCHEMA-DESCRIPTION-SENTINEL",
		"properties": map[string]interface{}{
			"spec": map[string]interface{}{
				"type":     "object",
				"required": []interface{}{"replicas"},
				"properties": map[string]interface{}{
					"replicas":   map[string]interface{}{"type": "integer", "default": int64(3)},
					"containers": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "object", "properties": map[string]interface{}{"image": map[string]interface{}{"type": "string"}}}},
				},
			},
		},
	})
	result := Build([]*unstructured.Unstructured{definition}, true)
	if result.Partial || result.Total != 1 || len(result.Items) != 1 || result.Items[0].Status != "Established" || result.Items[0].Scope != "Namespaced" {
		t.Fatalf("unexpected CRD browser result: %+v", result)
	}
	fields := map[string]SchemaField{}
	for _, field := range result.Items[0].Versions[0].Schema {
		fields[field.Path] = field
	}
	if !fields["spec.replicas"].Required || fields["spec.replicas"].Type != "integer" || fields["spec.containers[].image"].Type != "string" {
		t.Fatalf("nested schema paths or required fields are missing: %+v", fields)
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "SCHEMA-DESCRIPTION-SENTINEL") || strings.Contains(string(raw), `"default":`) {
		t.Fatalf("schema descriptions/default values were exposed: %s", raw)
	}

	partial := Build([]*unstructured.Unstructured{definition}, false)
	if !partial.Partial {
		t.Fatal("unsynchronized CRD inventory must be marked partial")
	}
}

func TestBuildTraversesCompositionAndArrayRequiredFields(t *testing.T) {
	definition := crd("widgets.example.test", map[string]interface{}{
		"type":     "object",
		"required": []interface{}{"spec"},
		"properties": map[string]interface{}{
			"spec": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"variant": map[string]interface{}{
						"oneOf": []interface{}{
							map[string]interface{}{"type": "object", "properties": map[string]interface{}{"alpha": map[string]interface{}{"type": "string"}}},
							map[string]interface{}{"type": "object", "properties": map[string]interface{}{"beta": map[string]interface{}{"type": "integer"}}},
						},
					},
					"containers": map[string]interface{}{
						"type": "array",
						"items": map[string]interface{}{
							"type":     "object",
							"required": []interface{}{"image"},
							"properties": map[string]interface{}{
								"image": map[string]interface{}{"type": "string"},
							},
						},
					},
				},
			},
		},
	})
	result := Build([]*unstructured.Unstructured{definition}, true)
	fields := map[string]SchemaField{}
	for _, field := range result.Items[0].Versions[0].Schema {
		fields[field.Path] = field
	}
	for _, path := range []string{"spec.variant.alpha", "spec.variant.beta", "spec.containers[].image"} {
		if _, ok := fields[path]; !ok {
			t.Fatalf("missing composition/array field %s: %+v", path, fields)
		}
	}
	if !fields["spec.containers[].image"].Required {
		t.Fatal("required field inside array items was not marked")
	}
	if !fields["spec"].Required {
		t.Fatal("top-level required field was not marked")
	}
}

func TestBuildCapsDefinitionAndTotalSchemaCounts(t *testing.T) {
	properties := map[string]interface{}{}
	for i := 0; i < 300; i++ {
		properties[fmt.Sprintf("field-%03d", i)] = map[string]interface{}{"type": "string"}
	}
	schema := map[string]interface{}{"type": "object", "properties": properties}
	objects := make([]*unstructured.Unstructured, 0, maxCRDs+5)
	for i := 0; i < maxCRDs+5; i++ {
		objects = append(objects, crd(fmt.Sprintf("crd-%03d.example.test", i), schema))
	}
	result := Build(objects, true)
	if result.Total != maxCRDs+5 || len(result.Items) != maxCRDs || !result.Truncated {
		t.Fatalf("definition limit was not enforced: total=%d listed=%d truncated=%v", result.Total, len(result.Items), result.Truncated)
	}
	fields := 0
	truncatedSchemas := false
	for _, definition := range result.Items {
		for _, version := range definition.Versions {
			fields += len(version.Schema)
			truncatedSchemas = truncatedSchemas || version.SchemaTruncated || definition.Truncated
		}
	}
	if fields > maxTotalSchemaFields || !truncatedSchemas {
		t.Fatalf("aggregate schema field limit was not enforced: fields=%d truncated=%v", fields, truncatedSchemas)
	}
}
