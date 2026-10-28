package findings

import (
	"fmt"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const tlsExpiryNoticeWindow = 30 * 24 * time.Hour

func tlsCertificateFindings(objects []*unstructured.Unstructured, now time.Time) []Finding {
	out := []Finding{}
	for _, secret := range objects {
		if secret.GetKind() != "Secret" || secret.GetDeletionTimestamp() != nil {
			continue
		}
		parsed, found, _ := unstructured.NestedBool(secret.Object, "status", "clusterBrainTLS", "parsed")
		if !found {
			continue
		}
		resource := cluster.Summary(secret)
		if !parsed {
			out = append(out, Finding{
				ID:   cluster.ID("Secret", secret.GetNamespace(), secret.GetName()) + "/tls_certificate_unparseable",
				Code: "tls_certificate_unparseable", Severity: "warning", Title: "TLS certificate validity could not be read",
				Resource: resource, Evidence: Evidence{Field: "data.tls.crt", Value: "Certificate is absent, malformed, or not parseable"},
				NextSteps: []string{"Verify that the TLS Secret contains a valid PEM encoded X.509 certificate. The Secret value is not retained or displayed."},
			})
			continue
		}
		expiryText, found, _ := unstructured.NestedString(secret.Object, "status", "clusterBrainTLS", "notAfter")
		if !found {
			continue
		}
		expiry, err := time.Parse(time.RFC3339, expiryText)
		if err != nil {
			continue
		}
		remaining := expiry.Sub(now)
		if remaining > tlsExpiryNoticeWindow {
			continue
		}
		severity, code, title := "warning", "tls_certificate_expiring", "TLS certificate expires within 30 days"
		value := fmt.Sprintf("expires at %s (%d days remaining)", expiry.UTC().Format(time.RFC3339), int(remaining.Hours()/24))
		if remaining <= 0 {
			severity, code, title = "critical", "tls_certificate_expired", "TLS certificate has expired"
			value = "expired at " + expiry.UTC().Format(time.RFC3339)
		}
		out = append(out, Finding{
			ID:   cluster.ID("Secret", secret.GetNamespace(), secret.GetName()) + "/" + code,
			Code: code, Severity: severity, Title: title, Resource: resource,
			Evidence:  Evidence{Field: "certificate.notAfter", Value: value},
			Details:   []FindingDetail{{Field: "certificate.notAfter", Value: expiry.UTC().Format(time.RFC3339)}},
			NextSteps: []string{"Renew the certificate through its configured certificate management workflow.", "Confirm the consuming Ingress or workload has received the renewed certificate."},
		})
	}
	for _, certificate := range objects {
		if certificate.GetKind() != "Certificate" || certificate.GetDeletionTimestamp() != nil {
			continue
		}
		resource := cluster.Summary(certificate)
		readyCondition := ""
		for _, condition := range resource.Conditions {
			if condition.Type == "Ready" {
				readyCondition = condition.Status
				if condition.Status == "False" {
					out = append(out, Finding{
						ID:   cluster.ID("Certificate", certificate.GetNamespace(), certificate.GetName()) + "/cert_manager_certificate_not_ready",
						Code: "cert_manager_certificate_not_ready", Severity: "warning", Title: "cert-manager Certificate is not Ready",
						Resource: resource, Evidence: Evidence{Field: "status.conditions.Ready", Value: "False; reason: " + condition.Reason},
						NextSteps: []string{"Inspect cert-manager events and issuer status to find why issuance or renewal is not complete."},
					})
				}
			}
		}
		expiryText, found, _ := unstructured.NestedString(certificate.Object, "status", "notAfter")
		if !found {
			continue
		}
		expiry, err := time.Parse(time.RFC3339, expiryText)
		if err != nil || expiry.Sub(now) > tlsExpiryNoticeWindow {
			continue
		}
		remaining := expiry.Sub(now)
		severity, code, title := "warning", "cert_manager_certificate_expiring", "cert-manager Certificate expires within 30 days"
		value := fmt.Sprintf("expires at %s (%d days remaining)", expiry.UTC().Format(time.RFC3339), int(remaining.Hours()/24))
		if remaining <= 0 {
			severity, code, title = "critical", "cert_manager_certificate_expired", "cert-manager Certificate has expired"
			value = "expired at " + expiry.UTC().Format(time.RFC3339)
		}
		if readyCondition == "False" && remaining <= 0 {
			severity = "critical"
		}
		out = append(out, Finding{
			ID:   cluster.ID("Certificate", certificate.GetNamespace(), certificate.GetName()) + "/" + code,
			Code: code, Severity: severity, Title: title, Resource: resource,
			Evidence:  Evidence{Field: "status.notAfter", Value: value},
			Details:   []FindingDetail{{Field: "status.notAfter", Value: expiry.UTC().Format(time.RFC3339)}},
			NextSteps: []string{"Review the configured cert-manager issuer and renewal conditions.", "Confirm the issued certificate is propagated to its consuming Secret and workload."},
		})
	}
	return out
}
