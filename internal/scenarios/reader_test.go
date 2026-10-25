package scenarios

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func TestObserverClientDoesNotInheritAdminCredentials(t *testing.T) {
	tokenCalls, podCalls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			tokenCalls++
			if r.URL.Path != "/api/v1/namespaces/test/serviceaccounts/observer/token" || r.Header.Get("Authorization") != "Bearer admin-only" {
				t.Error("unexpected controller request")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"apiVersion": "authentication.k8s.io/v1", "kind": "TokenRequest", "status": map[string]string{"token": "observer-only"}})
			return
		}
		podCalls++
		if r.URL.Path != "/api/v1/namespaces/test/pods" || r.Header.Get("Authorization") != "Bearer observer-only" {
			t.Error("admin credentials leaked to observer")
		}
		_ = json.NewEncoder(w).Encode(&corev1.PodList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []corev1.Pod{}})
	}))
	defer server.Close()
	admin, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL, BearerToken: "admin-only"})
	if err != nil {
		t.Fatal(err)
	}
	// Invalid private credentials/plugins would fail or execute if copied into
	// the observer. Only public trust settings and the minted token may transfer.
	parent := &rest.Config{Host: server.URL, BearerToken: "admin-only", Username: "private-user", Password: "private-password", ExecProvider: &clientcmdapi.ExecConfig{Command: "must-not-execute"}, TLSClientConfig: rest.TLSClientConfig{CertData: []byte("invalid-private-cert"), KeyData: []byte("invalid-private-key")}}
	reader, err := TokenReader(admin, parent)(context.Background(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.CoreV1().Pods("test").List(context.Background(), metav1.ListOptions{}); err != nil {
		t.Fatal(err)
	}
	if tokenCalls != 1 || podCalls != 1 {
		t.Fatal(tokenCalls, podCalls)
	}
}
