package cluster

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/client-go/rest"
)

func TestKubernetesLogsEnforcesServerSideBoundsAndRedacts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces/team/pods/app/log" {
			t.Error(r.URL.Path)
		}
		for key, want := range map[string]string{"container": "app", "tailLines": "50", "limitBytes": "32768", "sinceSeconds": "3600", "previous": "true", "timestamps": "true"} {
			if r.URL.Query().Get(key) != want {
				t.Errorf("missing bound %s", key)
			}
		}
		if r.URL.Query().Has("follow") {
			t.Error("unbounded following enabled")
		}
		_, _ = w.Write([]byte("password=do-not-return operator-key\n" + strings.Repeat("x", MaxLogBytes)))
	}))
	defer server.Close()
	reader, err := NewLogs(&rest.Config{Host: server.URL}, "operator-key")
	if err != nil {
		t.Fatal(err)
	}
	result, err := reader.Read(context.Background(), LogRequest{Namespace: "team", Name: "app", Container: "app", Lines: 50, Previous: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || strings.Contains(result.Text, "do-not-return") || strings.Contains(result.Text, "operator-key") {
		t.Fatal("unbounded or unredacted logs")
	}
}
