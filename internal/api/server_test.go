package api

import (
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/drainpreview"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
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
	}{{"GET", "/api/v1/resources", "", 401}, {"GET", "/api/v1/resources", "wrong", 401}, {"GET", "/api/v1/job-history", "", 401}, {"GET", "/api/v1/job-history", s.Token, 200}, {"GET", "/api/v1/crds", "", 401}, {"GET", "/api/v1/crds", s.Token, 200}, {"GET", "/api/v1/resources?limit=201", s.Token, 400}, {"GET", "/api/v1/resources?offset=-1", s.Token, 400}, {"GET", "/api/v1/resources?kind=Secret", s.Token, 400}, {"GET", "/api/v1/resources?namespace=a&limit=1", s.Token, 200}, {"GET", "/api/v1/resource?kind=Pod&namespace=a&name=pod", s.Token, 200}, {"GET", "/api/v1/resource?kind=Pod&namespace=a&name=missing", s.Token, 404}, {"POST", "/api/v1/resources", s.Token, 405}, {"GET", "/healthz", "", 200}, {"GET", "/readyz", "", 503}, {"GET", "/api/v1/unknown", s.Token, 404}} {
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

func TestDrainPreviewReturnsPartialForUnsyncedNode(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	r := httptest.NewRequest("GET", "/api/v1/drain-preview?node=worker-a", nil)
	r.Header.Set("Authorization", "Bearer "+s.Token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("unsynced Node returned %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Partial bool   `json:"partial"`
		Notice  string `json:"notice"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Partial || !strings.Contains(body.Notice, "not synchronized") {
		t.Fatalf("unsynced Node was not marked partial: %+v", body)
	}
}

func TestTopologyEndpointMarksIncompleteInventory(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	r := httptest.NewRequest("GET", "/api/v1/topology", nil)
	r.Header.Set("Authorization", "Bearer "+s.Token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("topology returned %d: %s", w.Code, w.Body.String())
	}
	var body struct {
		Partial bool   `json:"partial"`
		Notice  string `json:"notice"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Partial || !strings.Contains(body.Notice, "synchronization") {
		t.Fatalf("topology did not mark unsynchronized inventory: %+v", body)
	}
}

func TestSelectorEndpointValidatesAndScopesCachedPodMatches(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	for _, item := range []struct{ name, namespace, app, tier string }{
		{"web", "team-a", "shop", "frontend"},
		{"worker", "team-a", "shop", "batch"},
		{"web", "team-b", "shop", "frontend"},
	} {
		pod := &unstructured.Unstructured{Object: map[string]interface{}{"kind": "Pod", "metadata": map[string]interface{}{"name": item.name, "namespace": item.namespace, "labels": map[string]interface{}{"app": item.app, "tier": item.tier}}, "status": map[string]interface{}{"phase": "Running"}}}
		s.Store.Upsert("Pod", pod)
	}
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+s.Token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	if got := request("/api/v1/selectors?selector=app%20in%20%28"); got.Code != 400 {
		t.Fatalf("invalid selector returned %d", got.Code)
	}
	w := request("/api/v1/selectors?namespace=team-a&selector=app%3Dshop%2Ctier%20in%20%28frontend%2Cedge%29")
	if w.Code != 200 {
		t.Fatalf("selector request returned %d: %s", w.Code, w.Body.String())
	}
	var result struct {
		Total     int                  `json:"total"`
		Items     []inventory.Resource `json:"items"`
		Partial   bool                 `json:"partial"`
		Truncated bool                 `json:"truncated"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].Name != "web" || result.Items[0].Namespace != "team-a" || !result.Partial || result.Truncated {
		t.Fatalf("selector result is incorrect or missing sync state: %+v", result)
	}
}

func TestDrainPreviewIsAuthorizedBoundedAndClusterScoped(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	s.Store.Upsert("Node", &unstructured.Unstructured{Object: map[string]interface{}{"kind": "Node", "metadata": map[string]interface{}{"name": "worker-a"}}})
	s.Store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"kind": "Pod", "metadata": map[string]interface{}{"name": "web", "namespace": "team-a"}, "spec": map[string]interface{}{"nodeName": "worker-a"}, "status": map[string]interface{}{"phase": "Running"}}})
	request := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	if got := request("/api/v1/drain-preview?node=worker-a", ""); got.Code != 401 {
		t.Fatalf("unauthorized drain preview returned %d", got.Code)
	}
	if got := request("/api/v1/drain-preview?node=bad_name", s.Token); got.Code != 400 {
		t.Fatalf("invalid Node name returned %d", got.Code)
	}
	w := request("/api/v1/drain-preview?node=worker-a&namespace=team-b", s.Token)
	if w.Code != 200 {
		t.Fatalf("drain preview returned %d: %s", w.Code, w.Body.String())
	}
	var result drainpreview.Result
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.TotalPods != 1 || result.Pods[0].Resource.Namespace != "team-a" || !result.Partial || !strings.Contains(result.Notice, "does not call the eviction API") {
		t.Fatalf("preview was not cluster-wide or read-only: %+v", result)
	}
}
