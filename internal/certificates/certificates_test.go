package certificates

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestSanitizeSecretRetainsOnlyCertificateValidityMetadata(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "private.example"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	secret := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "v1", "kind": "Secret", "type": "kubernetes.io/tls", "metadata": map[string]interface{}{"name": "edge-cert", "namespace": "apps", "uid": "uid", "resourceVersion": "3", "annotations": map[string]interface{}{"sensitive": "annotation-value"}, "labels": map[string]interface{}{"private": "label-value"}}, "data": map[string]interface{}{"tls.crt": base64.StdEncoding.EncodeToString(certPEM), "tls.key": "cHJpdmF0ZS1rZXktdmFsdWU="}}}
	got, ok := SanitizeSecret(secret)
	if !ok {
		t.Fatal("expected TLS Secret to be tracked")
	}
	if _, exists := got.Object["data"]; exists {
		t.Fatal("Secret data retained")
	}
	if _, exists := got.Object["metadata"].(map[string]interface{})["annotations"]; exists {
		t.Fatal("annotations retained")
	}
	if strings.Contains(string(got.Object["status"].(map[string]interface{})[trackingField].(map[string]interface{})["notAfter"].(string)), "private") {
		t.Fatal("certificate subject leaked")
	}
	expiry := got.Object["status"].(map[string]interface{})[trackingField].(map[string]interface{})["notAfter"]
	if expiry != now.Add(24*time.Hour).Format(time.RFC3339) {
		t.Fatalf("expiry=%v", expiry)
	}
}

func TestSanitizeSecretIgnoresNonTLSAndMissingCertificate(t *testing.T) {
	for _, object := range []map[string]interface{}{
		{"type": "Opaque", "data": map[string]interface{}{"tls.crt": "YQ=="}},
	} {
		if _, ok := SanitizeSecret(&unstructured.Unstructured{Object: object}); ok {
			t.Fatal("unexpected Secret accepted")
		}
	}
	withoutCertificate, ok := SanitizeSecret(&unstructured.Unstructured{Object: map[string]interface{}{"type": "kubernetes.io/tls", "data": map[string]interface{}{"tls.key": "YQ=="}}})
	if !ok {
		t.Fatal("TLS Secret missing tls.crt should remain visible as an unparseable certificate")
	}
	if _, found, _ := unstructured.NestedBool(withoutCertificate.Object, "status", trackingField, "parsed"); !found {
		t.Fatal("missing certificate status was not retained")
	}
}

func TestSanitizersRetainDeletionTimestamp(t *testing.T) {
	deleted := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	for _, tc := range []struct {
		name     string
		object   *unstructured.Unstructured
		sanitize func(*unstructured.Unstructured) (*unstructured.Unstructured, bool)
	}{
		{"Secret", &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "v1", "kind": "Secret", "type": "kubernetes.io/tls", "metadata": map[string]interface{}{"name": "edge", "namespace": "apps"}}}, SanitizeSecret},
		{"Certificate", &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "cert-manager.io/v1", "kind": "Certificate", "metadata": map[string]interface{}{"name": "edge", "namespace": "apps"}}}, SanitizeCertificate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.object.SetDeletionTimestamp(&deleted)
			got, ok := tc.sanitize(tc.object)
			if !ok {
				t.Fatal("object was not sanitized")
			}
			if got.GetDeletionTimestamp() == nil || !got.GetDeletionTimestamp().Equal(&deleted) {
				t.Fatalf("deletion timestamp lost: %+v", got.GetDeletionTimestamp())
			}
		})
	}
}

func TestSanitizeCertificateDropsSpecAndFreeTextStatus(t *testing.T) {
	certificate := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "cert-manager.io/v1", "kind": "Certificate",
		"metadata": map[string]interface{}{"name": "edge", "namespace": "apps", "annotations": map[string]interface{}{"sensitive": "ANNOTATION-SENTINEL"}},
		"spec":     map[string]interface{}{"dnsNames": []interface{}{"private.example"}, "secretName": "edge-key"},
		"status":   map[string]interface{}{"notAfter": "2026-11-01T00:00:00Z", "conditions": []interface{}{map[string]interface{}{"type": "Ready", "status": "False", "reason": "Pending", "message": "PRIVATE-STATUS-SENTINEL"}}},
	}}
	got, ok := SanitizeCertificate(certificate)
	if !ok {
		t.Fatal("certificate was not sanitized")
	}
	raw, _ := got.MarshalJSON()
	for _, secret := range []string{"spec", "private.example", "edge-key", "ANNOTATION-SENTINEL", "PRIVATE-STATUS-SENTINEL"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("unapproved field retained: %s", secret)
		}
	}
	if expiry, found, _ := unstructured.NestedString(got.Object, "status", "notAfter"); !found || expiry != "2026-11-01T00:00:00Z" {
		t.Fatalf("expiry not retained: %q", expiry)
	}
}
