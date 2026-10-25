package scenarios

import (
	"context"
	"errors"
	"time"

	authnv1 "k8s.io/api/authentication/v1"
	authzv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
)

var errReaderPending = errors.New("observer permissions not yet effective")

// TokenReader creates a separate client without admin certificates, exec plugins,
// impersonation, auth-provider configuration or ambient credential transport.
func TokenReader(admin kubernetes.Interface, config *rest.Config) ReaderFactory {
	return func(ctx context.Context, ns string) (kubernetes.Interface, error) {
		token, err := admin.CoreV1().ServiceAccounts(ns).CreateToken(ctx, "observer", &authnv1.TokenRequest{Spec: authnv1.TokenRequestSpec{ExpirationSeconds: ptr.To(int64(3600))}}, metav1.CreateOptions{})
		if err != nil {
			return nil, err
		}
		if token.Status.Token == "" {
			return nil, errors.New("observer token unavailable")
		}
		cfg := &rest.Config{Host: config.Host, BearerToken: token.Status.Token, Timeout: 10 * time.Second, QPS: 5, Burst: 10, UserAgent: "cluster-brain-scenario-observer", TLSClientConfig: rest.TLSClientConfig{CAData: config.CAData, CAFile: config.CAFile, ServerName: config.ServerName, Insecure: config.Insecure}}
		return kubernetes.NewForConfig(cfg)
	}
}

func verifyReader(ctx context.Context, reader kubernetes.Interface, ns string) error {
	for _, check := range []struct {
		attributes authzv1.ResourceAttributes
		allowed    bool
	}{
		{authzv1.ResourceAttributes{Namespace: ns, Verb: "list", Resource: "pods"}, true},
		{authzv1.ResourceAttributes{Namespace: ns, Verb: "get", Group: "apps", Resource: "deployments", Name: appName}, true},
		{authzv1.ResourceAttributes{Namespace: ns, Verb: "list", Resource: "secrets"}, false},
		{authzv1.ResourceAttributes{Namespace: ns, Verb: "get", Resource: "pods", Subresource: "log"}, false},
		{authzv1.ResourceAttributes{Namespace: ns, Verb: "patch", Group: "apps", Resource: "deployments"}, false},
		{authzv1.ResourceAttributes{Namespace: ns, Verb: "create", Resource: "pods", Subresource: "exec"}, false},
		{authzv1.ResourceAttributes{Namespace: "default", Verb: "list", Resource: "pods"}, false},
		{authzv1.ResourceAttributes{Verb: "list", Resource: "nodes"}, false},
	} {
		result, err := reader.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, &authzv1.SelfSubjectAccessReview{Spec: authzv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &check.attributes}}, metav1.CreateOptions{})
		if err != nil {
			return err
		}
		if result.Status.EvaluationError != "" {
			return errUnexpected
		}
		if result.Status.Allowed != check.allowed {
			if check.allowed {
				return errReaderPending
			}
			return errUnexpected
		}
	}
	return nil
}

func waitReader(ctx context.Context, reader kubernetes.Interface, ns string) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := verifyReader(ctx, reader, ns)
		if !errors.Is(err, errReaderPending) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
