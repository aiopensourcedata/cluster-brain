package findings

import (
	"fmt"
	"math"
	"sort"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const quotaWarningRatio = 0.80
const maxQuotaDetails = 5
const maxLimitRangeDetails = 10

type FindingDetail struct {
	Field string `json:"field"`
	Value string `json:"value"`
	Note  string `json:"note,omitempty"`
}

type quotaDimension struct {
	name    string
	used    resource.Quantity
	hard    resource.Quantity
	percent int
}

func quotaFindings(u *unstructured.Unstructured) ([]FindingDetail, bool, int) {
	hard, _, _ := unstructured.NestedStringMap(u.Object, "status", "hard")
	used, _, _ := unstructured.NestedStringMap(u.Object, "status", "used")
	dimensions := []quotaDimension{}
	critical := false
	for name, hardText := range hard {
		usedText, ok := used[name]
		if !ok {
			continue
		}
		hardQuantity, err := resource.ParseQuantity(hardText)
		if err != nil {
			continue
		}
		usedQuantity, err := resource.ParseQuantity(usedText)
		if err != nil || usedQuantity.Sign() < 0 || hardQuantity.Sign() < 0 {
			continue
		}
		if hardQuantity.Sign() == 0 {
			if usedQuantity.Sign() == 0 {
				continue
			}
			dimensions = append(dimensions, quotaDimension{name: name, used: usedQuantity, hard: hardQuantity, percent: 100})
			critical = true
			continue
		}
		ratio := usedQuantity.AsApproximateFloat64() / hardQuantity.AsApproximateFloat64()
		if math.IsNaN(ratio) || ratio < quotaWarningRatio {
			continue
		}
		percent := 10000
		if !math.IsInf(ratio, 1) {
			percent = int(math.Round(ratio * 100))
			if percent > 10000 {
				percent = 10000
			}
		}
		if usedQuantity.Cmp(hardQuantity) >= 0 {
			critical = true
		}
		dimensions = append(dimensions, quotaDimension{name: name, used: usedQuantity, hard: hardQuantity, percent: percent})
	}
	if len(dimensions) == 0 {
		return nil, false, 0
	}
	dimensionCount := len(dimensions)
	sort.Slice(dimensions, func(i, j int) bool {
		if dimensions[i].percent != dimensions[j].percent {
			return dimensions[i].percent > dimensions[j].percent
		}
		return dimensions[i].name < dimensions[j].name
	})
	truncated := len(dimensions) > maxQuotaDetails
	if truncated {
		dimensions = dimensions[:maxQuotaDetails]
	}
	details := make([]FindingDetail, 0, len(dimensions)+1)
	for _, d := range dimensions {
		value := fmt.Sprintf("%s / %s (%d%%)", d.used.String(), d.hard.String(), d.percent)
		if d.hard.Sign() == 0 {
			value = d.used.String() + " used against a zero hard limit"
		}
		details = append(details, FindingDetail{Field: "status.used[" + d.name + "]", Value: value, Note: "Usage compared with the current ResourceQuota hard limit."})
	}
	if truncated {
		details = append(details, FindingDetail{Field: "status.hard", Value: "Additional high-usage quota dimensions omitted."})
	}
	return details, critical, dimensionCount
}

func constraintMap(u *unstructured.Unstructured, fields ...string) map[string]string {
	values, _, _ := unstructured.NestedStringMap(u.Object, fields...)
	return values
}

func constraintString(value interface{}) string {
	text, _ := value.(string)
	return text
}

func parseQuantity(values map[string]string, name string) (resource.Quantity, bool) {
	text, ok := values[name]
	if !ok {
		return resource.Quantity{}, false
	}
	quantity, err := resource.ParseQuantity(text)
	return quantity, err == nil
}

func limitRangeViolations(pod *unstructured.Unstructured, ranges []*unstructured.Unstructured) []FindingDetail {
	details := []FindingDetail{}
	for _, limitRange := range ranges {
		limits, _, _ := unstructured.NestedSlice(limitRange.Object, "spec", "limits")
		for _, rawLimit := range limits {
			limit, ok := rawLimit.(map[string]interface{})
			if !ok || constraintString(limit["type"]) != "Container" {
				continue
			}
			limitObject := &unstructured.Unstructured{Object: limit}
			minValues := constraintMap(limitObject, "min")
			maxValues := constraintMap(limitObject, "max")
			ratioValues := constraintMap(limitObject, "maxLimitRequestRatio")
			for _, containerField := range []string{"containers", "initContainers"} {
				containers, _, _ := unstructured.NestedSlice(pod.Object, "spec", containerField)
				for _, rawContainer := range containers {
					container, ok := rawContainer.(map[string]interface{})
					if !ok {
						continue
					}
					name := constraintString(container["name"])
					for _, dimension := range []string{"requests", "limits"} {
						actualValues, found, _ := unstructured.NestedStringMap(container, "resources", dimension)
						if !found {
							continue
						}
						for resourceName, actualText := range actualValues {
							actual, err := resource.ParseQuantity(actualText)
							if err != nil {
								continue
							}
							field := fmt.Sprintf("spec.%s[%s].resources.%s[%s]", containerField, name, dimension, resourceName)
							if minValue, ok := parseQuantity(minValues, resourceName); ok && actual.Cmp(minValue) < 0 {
								appendLimitRangeDetail(&details, field, actual.String()+" < min "+minValue.String(), limitRange)
							}
							if maxValue, ok := parseQuantity(maxValues, resourceName); ok && actual.Cmp(maxValue) > 0 {
								appendLimitRangeDetail(&details, field, actual.String()+" > max "+maxValue.String(), limitRange)
							}
						}
					}
					requests, _, _ := unstructured.NestedStringMap(container, "resources", "requests")
					containerLimits, _, _ := unstructured.NestedStringMap(container, "resources", "limits")
					for resourceName, ratioText := range ratioValues {
						request, requestOK := parseQuantity(requests, resourceName)
						limit, limitOK := parseQuantity(containerLimits, resourceName)
						maximumRatio, ratioErr := resource.ParseQuantity(ratioText)
						if !requestOK || !limitOK || request.Sign() <= 0 || ratioErr != nil {
							continue
						}
						actualRatio := limit.AsApproximateFloat64() / request.AsApproximateFloat64()
						if actualRatio > maximumRatio.AsApproximateFloat64() {
							value := fmt.Sprintf("limit/request ratio %.2f exceeds %s", actualRatio, maximumRatio.String())
							appendLimitRangeDetail(&details, fmt.Sprintf("spec.%s[%s].resources[%s]", containerField, name, resourceName), value, limitRange)
						}
					}
				}
			}
		}
	}
	sort.Slice(details, func(i, j int) bool {
		if details[i].Field != details[j].Field {
			return details[i].Field < details[j].Field
		}
		return details[i].Value < details[j].Value
	})
	if len(details) > maxLimitRangeDetails {
		details = append(details[:maxLimitRangeDetails], FindingDetail{Field: "LimitRange", Value: "Additional container constraint conflicts omitted."})
	}
	return details
}

func appendLimitRangeDetail(details *[]FindingDetail, field, value string, limitRange *unstructured.Unstructured) {
	note := "Conflicts with namespace LimitRange " + limitRange.GetName() + "."
	*details = append(*details, FindingDetail{Field: field, Value: value, Note: note})
}

func pdbHealth(u *unstructured.Unstructured) (current, desired, expected, allowed int64, unhealthy bool) {
	current, _, _ = unstructured.NestedInt64(u.Object, "status", "currentHealthy")
	desired, _, _ = unstructured.NestedInt64(u.Object, "status", "desiredHealthy")
	expected, _, _ = unstructured.NestedInt64(u.Object, "status", "expectedPods")
	allowed, _, _ = unstructured.NestedInt64(u.Object, "status", "disruptionsAllowed")
	return current, desired, expected, allowed, expected > 0 && current < desired
}
