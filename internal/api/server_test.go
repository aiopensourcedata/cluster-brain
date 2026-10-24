package api

import (
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPAuthorizationAndBounds(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	for _, ns := range []string{"a", "b"} {
		s.Store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "pod", "namespace": ns, "uid": ns}, "spec": map[string]interface{}{"password": "SHOULD-NEVER-LEAK"}}})
	}
	for _, tc := range []struct {
		method, path, token string
		code                int
	}{{"GET", "/api/v1/resources", "", 401}, {"GET", "/api/v1/resources", "wrong", 401}, {"GET", "/api/v1/resources?limit=201", s.Token, 400}, {"GET", "/api/v1/resources?offset=-1", s.Token, 400}, {"GET", "/api/v1/resources?kind=Secret", s.Token, 400}, {"GET", "/api/v1/resources?namespace=a&limit=1", s.Token, 200}, {"GET", "/api/v1/resource?kind=Pod&namespace=a&name=pod", s.Token, 200}, {"GET", "/api/v1/resource?kind=Pod&namespace=a&name=missing", s.Token, 404}, {"POST", "/api/v1/resources", s.Token, 405}, {"GET", "/healthz", "", 200}, {"GET", "/readyz", "", 503}, {"GET", "/api/v1/unknown", s.Token, 404}} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.token != "" {
			r.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Errorf("%s: got %d want %d: %s", tc.path, w.Code, tc.code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "SHOULD-NEVER-LEAK") {
			t.Fatal("sensitive object data leaked")
		}
		if strings.Contains(tc.path, "namespace=a&limit=1") {
			var body struct {
				Total int
				Items []struct{ Namespace string }
			}
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if body.Total != 1 || len(body.Items) != 1 || body.Items[0].Namespace != "a" {
				t.Fatal("namespace filtering failed")
			}
		}
	}
}
