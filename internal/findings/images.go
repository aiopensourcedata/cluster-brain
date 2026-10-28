package findings

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const maxSharedImageNamespaces = 5

type imageUse struct {
	pod       *unstructured.Unstructured
	container string
}

func imageString(value interface{}) string {
	image, _ := value.(string)
	return strings.TrimSpace(image)
}

func safePodSummary(pod *unstructured.Unstructured) inventory.Resource {
	resource := cluster.Summary(pod)
	for i := range resource.Containers {
		resource.Containers[i].Image = sanitize.Bound(sanitize.Text(resource.Containers[i].Image), 256)
	}
	return resource
}

// usesFloatingLatest reports Kubernetes image references with no explicit tag
// or the mutable latest tag. Digest-pinned references are excluded.
func usesFloatingLatest(image string) bool {
	if image == "" || strings.Contains(image, "@") {
		return false
	}
	lastSlash := strings.LastIndex(image, "/")
	lastColon := strings.LastIndex(image, ":")
	if lastColon <= lastSlash {
		return true
	}
	return strings.EqualFold(image[lastColon+1:], "latest")
}

func imageHygieneFindings(objects []*unstructured.Unstructured) []Finding {
	findings := []Finding{}
	uses := map[string]map[string]imageUse{}
	for _, pod := range objects {
		if pod.GetKind() != "Pod" || pod.GetDeletionTimestamp() != nil {
			continue
		}
		phase := cluster.Text(pod, "status", "phase")
		if phase == "Succeeded" || phase == "Failed" {
			continue
		}
		for _, field := range []string{"containers", "initContainers"} {
			containers, _, _ := unstructured.NestedSlice(pod.Object, "spec", field)
			for _, raw := range containers {
				container, ok := raw.(map[string]interface{})
				if !ok {
					continue
				}
				name := imageString(container["name"])
				image := imageString(container["image"])
				if image == "" {
					continue
				}
				if uses[image] == nil {
					uses[image] = map[string]imageUse{}
				}
				if _, exists := uses[image][pod.GetNamespace()]; !exists {
					uses[image][pod.GetNamespace()] = imageUse{pod: pod, container: name}
				}
				policy := imageString(container["imagePullPolicy"])
				safeImage := sanitize.Bound(sanitize.Text(image), 256)
				fieldPath := "spec." + field + "[" + name + "]"
				if policy == "" {
					findings = append(findings, Finding{
						ID:        cluster.ID("Pod", pod.GetNamespace(), pod.GetName()) + "/image_pull_policy_missing/" + name,
						Code:      "image_pull_policy_missing",
						Severity:  "warning",
						Title:     "Image pull policy is not recorded",
						Resource:  safePodSummary(pod),
						Evidence:  Evidence{Field: fieldPath + ".imagePullPolicy", Value: "Not set in this Pod spec", Container: name},
						Details:   []FindingDetail{{Field: fieldPath + ".image", Value: safeImage, Note: "Kubernetes API defaulting may supply an effective policy; verify the live Pod and source manifest."}},
						NextSteps: []string{"Check the live Pod and workload template to confirm the effective image pull policy.", "Set the intended policy explicitly in the workload source if it is currently ambiguous."},
					})
				}
				if usesFloatingLatest(image) {
					details := []FindingDetail{{Field: fieldPath + ".imagePullPolicy", Value: policyOrDefaultNotice(policy)}}
					steps := []string{"Prefer an immutable image digest or a versioned tag for reproducible rollouts."}
					if policy != "Always" {
						steps = append(steps, "Confirm whether the configured pull policy can reuse a previously cached image.")
					}
					findings = append(findings, Finding{
						ID:        cluster.ID("Pod", pod.GetNamespace(), pod.GetName()) + "/image_latest_tag/" + name,
						Code:      "image_latest_tag",
						Severity:  "warning",
						Title:     "Image uses a floating latest tag",
						Resource:  safePodSummary(pod),
						Evidence:  Evidence{Field: fieldPath + ".image", Value: safeImage, Container: name},
						Details:   details,
						NextSteps: steps,
					})
				}
			}
		}
	}

	images := make([]string, 0, len(uses))
	for image := range uses {
		if len(uses[image]) > 1 {
			images = append(images, image)
		}
	}
	sort.Strings(images)
	for _, image := range images {
		namespaces := make([]string, 0, len(uses[image]))
		for namespace := range uses[image] {
			namespaces = append(namespaces, namespace)
		}
		sort.Strings(namespaces)
		first := uses[image][namespaces[0]]
		displayed := namespaces
		truncated := len(displayed) > maxSharedImageNamespaces
		if truncated {
			displayed = displayed[:maxSharedImageNamespaces]
		}
		details := []FindingDetail{{Field: "namespaces", Value: strings.Join(displayed, ", ")}}
		if truncated {
			details = append(details, FindingDetail{Field: "namespaces", Value: "Additional namespaces omitted."})
		}
		digest := sha256.Sum256([]byte(image))
		safeImage := sanitize.Bound(sanitize.Text(image), 256)
		findings = append(findings, Finding{
			ID:        cluster.ID("Pod", first.pod.GetNamespace(), first.pod.GetName()) + "/image_shared_across_namespaces/" + hex.EncodeToString(digest[:8]),
			Code:      "image_shared_across_namespaces",
			Severity:  "warning",
			Title:     "Image is used in multiple namespaces",
			Resource:  safePodSummary(first.pod),
			Evidence:  Evidence{Field: "spec.containers[].image", Value: safeImage, Container: first.container},
			Details:   details,
			NextSteps: []string{"Review whether namespaces should use the same immutable image version and release policy."},
		})
	}
	return findings
}

func policyOrDefaultNotice(policy string) string {
	if policy == "" {
		return "Not set in this Pod spec; Kubernetes API defaulting may supply an effective value."
	}
	return policy
}
