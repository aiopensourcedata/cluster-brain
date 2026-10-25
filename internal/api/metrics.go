package api

import (
	"net/http"
	"strconv"

	"k8s.io/apimachinery/pkg/util/validation"
)

func (s *Server) serveMetrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, namespace, name := q.Get("kind"), q.Get("namespace"), q.Get("name")
	if kind != "" && kind != "Pod" && kind != "Node" {
		fail(w, 400, "invalid_parameter", "metrics kind must be Pod or Node")
		return
	}
	if name != "" && len(validation.IsDNS1123Subdomain(name)) > 0 {
		fail(w, 400, "invalid_parameter", "invalid resource name")
		return
	}
	if kind == "Node" && namespace != "" {
		fail(w, 400, "invalid_parameter", "Node metrics are cluster-scoped")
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
	write(w, 200, s.Metrics.Snapshot(kind, namespace, name, limit, offset))
}
