package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/ai"
	"github.com/aiopensourcedata/cluster-brain/internal/cluster"
	"github.com/aiopensourcedata/cluster-brain/internal/crdbrowser"
	"github.com/aiopensourcedata/cluster-brain/internal/drainpreview"
	"github.com/aiopensourcedata/cluster-brain/internal/findings"
	"github.com/aiopensourcedata/cluster-brain/internal/inventory"
	"github.com/aiopensourcedata/cluster-brain/internal/jobhistory"
	"github.com/aiopensourcedata/cluster-brain/internal/metrics"
	"github.com/aiopensourcedata/cluster-brain/internal/notifications"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	"github.com/aiopensourcedata/cluster-brain/internal/topology"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
)

type Server struct {
	Store         *cluster.Store
	Token         string
	StaticDir     string
	AI            *ai.Service
	Tools         *tools.Registry
	Metrics       *metrics.Service
	Notifications *notifications.Service
}

func write(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	write(w, status, map[string]interface{}{"error": map[string]string{"code": code, "message": message}})
}
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if r.Method != "GET" && r.Method != "PUT" && r.Method != "POST" {
			fail(w, 405, "method_not_allowed", "Unsupported HTTP method")
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") && r.Method != "GET" {
			fail(w, 405, "method_not_allowed", "Only GET is supported here")
			return
		}
		switch r.URL.Path {
		case "/healthz":
			write(w, 200, map[string]string{"status": "alive"})
			return
		case "/readyz":
			ready, _, _ := s.Store.SyncStatus()
			if !ready {
				fail(w, 503, "sync_pending", "Inventory has not completed initial synchronization")
			} else {
				write(w, 200, map[string]string{"status": "ready"})
			}
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if !policy.Authorized(r, s.Token) {
				w.Header().Set("WWW-Authenticate", "Bearer")
				fail(w, 401, "unauthorized", "A valid operator token is required")
				return
			}
			if s.notificationRoutes(w, r) {
				return
			}
			if s.intelligence(w, r) {
				return
			}
			if r.Method != "GET" {
				fail(w, 405, "read_only", "Kubernetes operations are read-only")
				return
			}
			s.route(w, r)
			return
		}
		if r.Method != "GET" {
			fail(w, 405, "method_not_allowed", "Only GET is supported for static content")
			return
		}
		if s.StaticDir == "" {
			fail(w, 404, "not_found", "Frontend build unavailable")
			return
		}
		clean := filepath.Clean("/" + r.URL.Path)
		path := filepath.Join(s.StaticDir, clean)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			http.ServeFile(w, r, path)
			return
		}
		if strings.Contains(filepath.Base(clean), ".") {
			fail(w, 404, "not_found", "Asset not found")
			return
		}
		http.ServeFile(w, r, filepath.Join(s.StaticDir, "index.html"))
	})
}
func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ns := q.Get("namespace")
	kind := q.Get("kind")
	search := strings.ToLower(q.Get("search"))
	if (ns != "" && len(validation.IsDNS1123Label(ns)) > 0) || len(search) > 200 || len(kind) > 40 || len(q.Get("status")) > 100 {
		fail(w, 400, "invalid_parameter", "Invalid namespace, kind or search length")
		return
	}
	if kind != "" {
		found := false
		for _, d := range cluster.Definitions {
			found = found || d.Kind == kind
		}
		if !found {
			fail(w, 400, "invalid_kind", "Unsupported resource kind")
			return
		}
	}
	if r.URL.Path == "/api/v1/status" {
		s.serveStatus(w)
		return
	}
	if r.URL.Path == "/api/v1/metrics" {
		s.serveMetrics(w, r)
		return
	}
	objects := s.Store.Objects()
	scoped := []*unstructured.Unstructured{}
	for _, u := range objects {
		if ns == "" || u.GetNamespace() == ns || u.GetKind() == "Namespace" && u.GetName() == ns {
			scoped = append(scoped, u)
		}
	}
	switch r.URL.Path {
	case "/api/v1/crds":
		_, synced, _ := s.Store.SyncStatus()
		write(w, 200, crdbrowser.Build(objects, synced["CustomResourceDefinition"]))
	case "/api/v1/job-history":
		_, synced, _ := s.Store.SyncStatus()
		write(w, 200, jobhistory.Build(scoped, synced))
	case "/api/v1/drain-preview":
		nodeName := q.Get("node")
		if len(validation.IsDNS1123Subdomain(nodeName)) > 0 {
			fail(w, 400, "invalid_parameter", "node must be a valid Kubernetes Node name")
			return
		}
		_, synced, _ := s.Store.SyncStatus()
		result, found := drainpreview.Build(objects, nodeName, synced)
		if !found {
			if !synced["Node"] {
				result.Partial = true
				result.Notice = strings.TrimSpace(result.Notice + " Node inventory is not synchronized; the node may exist but is not visible yet.")
				write(w, 200, result)
				return
			}
			fail(w, 404, "not_found", "Node is absent from the synchronized inventory")
			return
		}
		write(w, 200, result)
	case "/api/v1/selectors":
		selectorText := q.Get("selector")
		if selectorText == "" || len(selectorText) > 512 {
			fail(w, 400, "invalid_selector", "selector must be nonempty and at most 512 characters")
			return
		}
		selector, err := labels.Parse(selectorText)
		if err != nil {
			fail(w, 400, "invalid_selector", "selector is not a valid Kubernetes label selector")
			return
		}
		items := []inventory.Resource{}
		total := 0
		for _, u := range scoped {
			if u.GetKind() == "Pod" && selector.Matches(labels.Set(u.GetLabels())) {
				total++
				if len(items) < 100 {
					items = append(items, cluster.Summary(u))
				}
			}
		}
		_, synced, _ := s.Store.SyncStatus()
		partial := !synced["Pod"]
		notice := "Matches use the synchronized cached Pod inventory."
		if partial {
			notice = "The Pod watch is unsynchronized; cached results may be incomplete."
		}
		write(w, 200, map[string]interface{}{"items": items, "total": total, "truncated": total > len(items), "partial": partial, "notice": notice})
	case "/api/v1/resources":
		limit, offset := 100, 0
		var err error
		if q.Has("limit") {
			limit, err = strconv.Atoi(q.Get("limit"))
			if err != nil || limit < 1 || limit > 200 {
				fail(w, 400, "invalid_parameter", "limit must be 1–200")
				return
			}
		}
		if q.Has("offset") {
			offset, err = strconv.Atoi(q.Get("offset"))
			if err != nil || offset < 0 {
				fail(w, 400, "invalid_parameter", "offset must be nonnegative")
				return
			}
		}
		items := []inventory.Resource{}
		for _, u := range scoped {
			if u.GetKind() == "Event" || (kind != "" && u.GetKind() != kind) || !strings.Contains(strings.ToLower(u.GetName()), search) {
				continue
			}
			res := cluster.Summary(u)
			if q.Get("status") != "" && res.Status != q.Get("status") {
				continue
			}
			items = append(items, res)
		}
		total := len(items)
		if offset > total {
			offset = total
		}
		end := min(offset+limit, total)
		write(w, 200, map[string]interface{}{"items": items[offset:end], "total": total, "offset": offset, "limit": limit})
	case "/api/v1/resource":
		name := q.Get("name")
		if name == "" || kind == "" {
			fail(w, 400, "invalid_parameter", "kind and name are required")
			return
		}
		for _, u := range scoped {
			if u.GetKind() == kind && u.GetName() == name && u.GetNamespace() == ns && kind != "Event" {
				write(w, 200, map[string]interface{}{"resource": cluster.Summary(u), "events": cluster.Events(scoped, ns, string(u.GetUID()))})
				return
			}
		}
		fail(w, 404, "not_found", "Resource is absent from the synchronized inventory")
	case "/api/v1/events":
		write(w, 200, map[string]interface{}{"items": cluster.Events(scoped, ns, "")})
	case "/api/v1/topology":
		ready, _, warnings := s.Store.SyncStatus()
		write(w, 200, topology.Build(scoped).WithSyncStatus(ready, warnings))
	case "/api/v1/findings":
		s.serveFindings(w, r, scoped)
	case "/api/v1/overview":
		counts := map[string]int{}
		pods := map[string]int{}
		nodes := map[string]int{}
		workloads := []inventory.Resource{}
		for _, u := range scoped {
			if u.GetKind() == "Event" {
				continue
			}
			counts[u.GetKind()]++
			res := cluster.Summary(u)
			if res.Kind == "Pod" {
				pods[res.Status]++
			}
			if res.Kind == "Node" {
				nodes[res.Status]++
			}
			if res.Kind == "Deployment" || res.Kind == "StatefulSet" || res.Kind == "DaemonSet" || res.Kind == "Job" || res.Kind == "CronJob" {
				if len(workloads) < 100 {
					workloads = append(workloads, res)
				}
			}
		}
		warningObjects := []*unstructured.Unstructured{}
		for _, u := range scoped {
			if u.GetKind() == "Event" && cluster.Text(u, "type") == "Warning" {
				warningObjects = append(warningObjects, u)
			}
		}
		warnings := cluster.Events(warningObjects, ns, "")
		health, partial := s.healthFindings(scoped)
		write(w, 200, map[string]interface{}{"findings": findings.Page(health, partial, 20, 0), "counts": counts, "podStates": pods, "nodeStates": nodes, "workloads": workloads, "warnings": warnings, "warningGroups": cluster.CorrelateEvents(warnings, 10*time.Minute), "workloadsTruncated": counts["Deployment"]+counts["StatefulSet"]+counts["DaemonSet"]+counts["Job"]+counts["CronJob"] > 100})
	default:
		fail(w, 404, "not_found", "API endpoint not found")
	}
}

func (s *Server) serveStatus(w http.ResponseWriter) {
	ready, states, warnings := s.Store.SyncStatus()
	aiState := map[string]interface{}{"enabled": false, "reason": "Configure a provider in Settings"}
	if s.AI != nil {
		cfg := s.AI.Config()
		aiState["enabled"] = cfg.Enabled
		aiState["provider"] = cfg.Provider
		aiState["model"] = cfg.Model
	}
	write(w, 200, map[string]interface{}{"version": "0.5.0", "synced": ready, "resources": states, "watchErrorAt": warnings, "observedAt": time.Now().UTC(), "ai": aiState, "logsEnabled": s.Tools != nil && s.Tools.LogsEnabled, "metrics": map[string]bool{"enabled": s.Metrics != nil}, "history": map[string]bool{"enabled": false}, "access": "installation-scoped operator; read-only Kubernetes; provider administration"})
}
