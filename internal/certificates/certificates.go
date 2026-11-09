// Package certificates extracts public validity metadata from TLS Secrets.
package certificates

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const trackingField = "clusterBrainTLS"

// SanitizeCertificate keeps only identity and the expiry/readiness fields used
// by findings. It deliberately drops spec, annotations, and condition messages.
func SanitizeCertificate(certificate *unstructured.Unstructured) (*unstructured.Unstructured, bool) {
	if certificate == nil {
		return nil, false
	}
	redacted := &unstructured.Unstructured{Object: map[string]interface{}{}}
	redacted.SetAPIVersion(certificate.GetAPIVersion())
	redacted.SetKind("Certificate")
	redacted.SetName(certificate.GetName())
	redacted.SetNamespace(certificate.GetNamespace())
	redacted.SetUID(certificate.GetUID())
	redacted.SetResourceVersion(certificate.GetResourceVersion())
	redacted.SetCreationTimestamp(certificate.GetCreationTimestamp())
	redacted.SetDeletionTimestamp(certificate.GetDeletionTimestamp())
	status := map[string]interface{}{}
	if notAfter, found, _ := unstructured.NestedString(certificate.Object, "status", "notAfter"); found {
		status["notAfter"] = notAfter
	}
	conditions, _, _ := unstructured.NestedSlice(certificate.Object, "status", "conditions")
	safeConditions := []interface{}{}
	for _, raw := range conditions {
		condition, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		typeName := stringField(condition["type"])
		if typeName != "Ready" {
			continue
		}
		safeConditions = append(safeConditions, map[string]interface{}{
			"type": typeName, "status": stringField(condition["status"]), "reason": stringField(condition["reason"]),
		})
	}
	if len(safeConditions) > 0 {
		status["conditions"] = safeConditions
	}
	redacted.Object["status"] = status
	return redacted, true
}

// SanitizeSecret returns only metadata and parsed certificate validity fields.
// Secret data, annotations, labels, and all unrecognized fields are discarded.
func SanitizeSecret(secret *unstructured.Unstructured) (*unstructured.Unstructured, bool) {
	if secret == nil {
		return nil, false
	}
	redacted := metadataOnly(secret)
	secretType := stringField(secret.Object["type"])
	if secretType != "kubernetes.io/tls" {
		return redacted, false
	}
	if tracked, found, _ := unstructured.NestedMap(secret.Object, "status", trackingField); found {
		redacted.Object["type"] = secretType
		redacted.Object["status"] = map[string]interface{}{trackingField: tracked}
		return redacted, true
	}
	encoded, _, _ := unstructured.NestedString(secret.Object, "data", "tls.crt")
	redacted.Object["type"] = secretType

	metadata := map[string]interface{}{}
	if expiry, ok := certificateExpiry(encoded); encoded != "" && ok {
		metadata["notAfter"] = expiry.UTC().Format(time.RFC3339)
		metadata["parsed"] = true
	} else {
		metadata["parsed"] = false
	}
	redacted.Object["status"] = map[string]interface{}{trackingField: metadata}
	return redacted, true
}

// metadataOnly strips a Secret down to fields needed for stable cache identity.
func metadataOnly(secret *unstructured.Unstructured) *unstructured.Unstructured {
	redacted := &unstructured.Unstructured{Object: map[string]interface{}{}}
	redacted.SetAPIVersion(secret.GetAPIVersion())
	redacted.SetKind("Secret")
	redacted.SetName(secret.GetName())
	redacted.SetNamespace(secret.GetNamespace())
	redacted.SetUID(secret.GetUID())
	redacted.SetResourceVersion(secret.GetResourceVersion())
	redacted.SetCreationTimestamp(secret.GetCreationTimestamp())
	redacted.SetDeletionTimestamp(secret.GetDeletionTimestamp())
	return redacted
}

func certificateExpiry(encoded string) (time.Time, bool) {
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return time.Time{}, false
	}
	block, _ := pem.Decode(der)
	if block == nil || block.Type != "CERTIFICATE" {
		return time.Time{}, false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || cert.NotAfter.IsZero() {
		return time.Time{}, false
	}
	return cert.NotAfter, true
}

func stringField(value interface{}) string {
	text, _ := value.(string)
	return text
}
