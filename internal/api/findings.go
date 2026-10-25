package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func (s *Server) healthFindings(objects []*unstructured.Unstructured) ([]findings.Finding, bool) {
	ready, states, warnings := s.Store.SyncStatus()
	return findings.Scan(objects, states, time.Now()), !ready || len(warnings) > 0
}
func (s *Server) serveFindings(w http.ResponseWriter, r *http.Request, objects []*unstructured.Unstructured) {
	q := r.URL.Query()
	severity := q.Get("severity")
	if severity != "" && severity != "critical" && severity != "warning" {
		fail(w, 400, "invalid_parameter", "severity must be critical or warning")
		return
	}
	limit, offset := 100, 0
	if q.Has("limit") {
		v, err := strconv.Atoi(q.Get("limit"))
		if err != nil || v < 1 || v > 200 {
			fail(w, 400, "invalid_parameter", "limit must be 1–200")
			return
		}
		limit = v
	}
	if q.Has("offset") {
		v, err := strconv.Atoi(q.Get("offset"))
		if err != nil || v < 0 {
			fail(w, 400, "invalid_parameter", "offset must be nonnegative")
			return
		}
		offset = v
	}
	all, partial := s.healthFindings(objects)
	selected := []findings.Finding{}
	for _, f := range all {
		if (severity == "" || f.Severity == severity) && (q.Get("kind") == "" || f.Resource.Kind == q.Get("kind")) {
			selected = append(selected, f)
		}
	}
	write(w, 200, findings.Page(selected, partial, limit, offset))
}
