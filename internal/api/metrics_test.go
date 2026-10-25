package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/metrics"
)

func TestMetricsHTTPAuthorizationValidationAndDisabledState(t *testing.T) {
	s := &Server{Store: cluster.New(), Token: strings.Repeat("x", 32)}
	if r := call(s, "GET", "/api/v1/metrics", nil, false); r.Code != 401 {
		t.Fatal(r.Code)
	}
	for _, query := range []string{"kind=Deployment", "kind=Node&namespace=a", "limit=201", "offset=-1", "name=INVALID", "namespace=INVALID"} {
		if r := call(s, "GET", "/api/v1/metrics?"+query, nil, true); r.Code != 400 {
			t.Fatal(query, r.Code)
		}
	}
	r := call(s, "GET", "/api/v1/metrics", nil, true)
	var result metrics.Result
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil || r.Code != 200 || result.Status != "disabled" || len(result.Items) != 0 {
		t.Fatal(r.Body, err)
	}
	if r = call(s, "POST", "/api/v1/metrics", nil, true); r.Code != 405 {
		t.Fatal(r.Code)
	}
}
