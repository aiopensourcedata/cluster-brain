// Package crdbrowser exposes bounded structural metadata from installed CRDs.
// It deliberately excludes schema descriptions, defaults, and instance values.
package crdbrowser

import (
	"sort"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	maxCRDs              = 100
	maxVersions          = 20
	maxSchemaPath        = 300
	maxTotalSchemaFields = 10000
	maxSchemaDepth       = 8
	maxSchemaPathLength  = 256
)

type SchemaField struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Depth    int    `json:"depth"`
}

type Version struct {
	Name            string        `json:"name"`
	Served          bool          `json:"served"`
	Storage         bool          `json:"storage"`
	Schema          []SchemaField `json:"schema"`
	SchemaTruncated bool          `json:"schemaTruncated"`
}

type Definition struct {
	Name      string    `json:"name"`
	Group     string    `json:"group"`
	Plural    string    `json:"plural"`
	Kind      string    `json:"kind"`
	Scope     string    `json:"scope"`
	Status    string    `json:"status"`
	Versions  []Version `json:"versions"`
	Truncated bool      `json:"truncated"`
}

type Result struct {
	Items     []Definition `json:"items"`
	Total     int          `json:"total"`
	Truncated bool         `json:"truncated"`
	Partial   bool         `json:"partial"`
	Notice    string       `json:"notice"`
}

func schemaRequired(schema map[string]interface{}, fallback map[string]bool) map[string]bool {
	names, found, _ := unstructured.NestedStringSlice(schema, "required")
	if !found || len(names) == 0 {
		return fallback
	}
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

func schemaPaths(schema map[string]interface{}, prefix string, depth int, required map[string]bool, fields *[]SchemaField) bool {
	// A schema's own required list applies to its properties, including at the
	// root and inside array items/additionalProperties.
	required = schemaRequired(schema, required)
	properties, _, _ := unstructured.NestedMap(schema, "properties")
	if len(properties) > 0 {
		names := make([]string, 0, len(properties))
		for name := range properties {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if len(*fields) >= maxSchemaPath {
				return true
			}
			property, ok := properties[name].(map[string]interface{})
			if !ok {
				continue
			}
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			if len(path) > maxSchemaPathLength {
				return true
			}
			typeName, _, _ := unstructured.NestedString(property, "type")
			if typeName == "" {
				typeName = "unspecified"
			}
			*fields = append(*fields, SchemaField{Path: path, Type: typeName, Required: required[name], Depth: depth})
			if depth >= maxSchemaDepth {
				if child, found, _ := unstructured.NestedMap(property, "properties"); found && len(child) > 0 {
					return true
				}
				continue
			}
			childRequired := map[string]bool{}
			requiredNames, _, _ := unstructured.NestedStringSlice(property, "required")
			for _, requiredName := range requiredNames {
				childRequired[requiredName] = true
			}
			if schemaPaths(property, path, depth+1, childRequired, fields) {
				return true
			}
			if items, found, _ := unstructured.NestedMap(property, "items"); found {
				if depth >= maxSchemaDepth {
					return true
				}
				if schemaPaths(items, path+"[]", depth+1, nil, fields) {
					return true
				}
			}
			if additional, found, _ := unstructured.NestedMap(property, "additionalProperties"); found {
				if depth >= maxSchemaDepth {
					return true
				}
				if schemaPaths(additional, path+"{}", depth+1, nil, fields) {
					return true
				}
			}
		}
	}
	// Composition keywords are common in CRD schemas. Traverse each variant at
	// the same path so its properties are visible to the structural browser.
	for _, keyword := range []string{"oneOf", "anyOf", "allOf"} {
		variants, _, _ := unstructured.NestedSlice(schema, keyword)
		for _, raw := range variants {
			variant, ok := raw.(map[string]interface{})
			if !ok {
				continue
			}
			if schemaPaths(variant, prefix, depth, nil, fields) {
				return true
			}
		}
	}
	return false
}

func definition(u *unstructured.Unstructured) Definition {
	d := Definition{Name: u.GetName(), Group: text(u, "spec", "group"), Plural: text(u, "spec", "names", "plural"), Kind: text(u, "spec", "names", "kind"), Scope: text(u, "spec", "scope"), Status: "NotEstablished", Versions: []Version{}}
	conditions, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, raw := range conditions {
		condition, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if condition["type"] == "Established" && condition["status"] == "True" {
			d.Status = "Established"
		}
		if condition["type"] == "Terminating" && condition["status"] == "True" {
			d.Status = "Terminating"
		}
	}
	versions, _, _ := unstructured.NestedSlice(u.Object, "spec", "versions")
	for i, raw := range versions {
		if i >= maxVersions {
			d.Truncated = true
			break
		}
		version, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		name, _, _ := unstructured.NestedString(version, "name")
		served, _, _ := unstructured.NestedBool(version, "served")
		storage, _, _ := unstructured.NestedBool(version, "storage")
		v := Version{Name: name, Served: served, Storage: storage, Schema: []SchemaField{}}
		root, found, _ := unstructured.NestedMap(version, "schema", "openAPIV3Schema")
		if found {
			required := map[string]bool{}
			requiredNames, _, _ := unstructured.NestedStringSlice(root, "required")
			for _, field := range requiredNames {
				required[field] = true
			}
			v.SchemaTruncated = schemaPaths(root, "", 0, required, &v.Schema)
		}
		d.Versions = append(d.Versions, v)
	}
	return d
}

func text(u *unstructured.Unstructured, fields ...string) string {
	value, _, _ := unstructured.NestedString(u.Object, fields...)
	return value
}

func Build(objects []*unstructured.Unstructured, synced bool) Result {
	crds := []*unstructured.Unstructured{}
	for _, object := range objects {
		if object.GetKind() == "CustomResourceDefinition" && object.GetDeletionTimestamp() == nil {
			crds = append(crds, object)
		}
	}
	sort.Slice(crds, func(i, j int) bool { return crds[i].GetName() < crds[j].GetName() })
	total := len(crds)
	if len(crds) > maxCRDs {
		crds = crds[:maxCRDs]
	}
	definitions := make([]Definition, 0, len(crds))
	remainingFields := maxTotalSchemaFields
	for _, crd := range crds {
		item := definition(crd)
		for versionIndex := range item.Versions {
			version := &item.Versions[versionIndex]
			if len(version.Schema) > remainingFields {
				version.Schema = version.Schema[:remainingFields]
				version.SchemaTruncated = true
				item.Truncated = true
			}
			remainingFields -= len(version.Schema)
			if remainingFields == 0 && versionIndex < len(item.Versions)-1 {
				item.Truncated = true
				item.Versions = item.Versions[:versionIndex+1]
				break
			}
		}
		definitions = append(definitions, item)
	}
	result := Result{Items: definitions, Total: total, Truncated: total > maxCRDs, Partial: !synced, Notice: "Shows installed CRD metadata and bounded schema paths only. Schema descriptions, defaults, custom resource instances, and instance values are not returned."}
	return result
}
