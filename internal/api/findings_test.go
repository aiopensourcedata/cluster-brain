package api

import (
	"encoding/json"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"strings"
	"testing"
)

func TestHealthFindingsAPI(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	for _, ns := range []string{"a", "b"} {
		s.Store.Upsert("Pod", &unstructured.Unstructured{Object: map[string]interface{}{"metadata": map[string]interface{}{"name": "failed", "namespace": ns, "resourceVersion": "5"}, "spec": map[string]interface{}{"password": "SECRET-SENTINEL"}, "status": map[string]interface{}{"phase": "Failed"}}})
	}
	if r := call(s, "GET", "/api/v1/findings", nil, false); r.Code != 401 {
		t.Fatal(r.Code)
	}
	for _, query := range []string{"limit=0", "limit=201", "offset=-1", "severity=unknown", "namespace=Invalid", "kind=Secret"} {
		if r := call(s, "GET", "/api/v1/findings?"+query, nil, true); r.Code != 400 {
			t.Fatal(query, r.Code)
		}
	}
	r := call(s, "GET", "/api/v1/findings?namespace=a&severity=critical&limit=1", nil, true)
	var result findings.Result
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil || r.Code != 200 || result.Total != 1 || len(result.Items) != 1 || result.Items[0].Resource.Namespace != "a" || !result.Partial {
		t.Fatal(r.Body, err)
	}
	if strings.Contains(r.Body.String(), "SECRET-SENTINEL") {
		t.Fatal("spec leaked")
	}
	r = call(s, "GET", "/api/v1/overview?namespace=b", nil, true)
	var overview struct{ Findings findings.Result }
	if err := json.Unmarshal(r.Body.Bytes(), &overview); err != nil || overview.Findings.Total != 1 || overview.Findings.Items[0].Resource.Namespace != "b" {
		t.Fatal(r.Body, err)
	}
	if r = call(s, "POST", "/api/v1/findings", nil, true); r.Code != 405 {
		t.Fatal(r.Code)
	}
}
