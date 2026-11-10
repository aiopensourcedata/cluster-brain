package experiments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
)

// Only the report DTO subset is imported. This package cannot construct a fault
// controller or Kubernetes write client.
type controllerReport struct {
	SchemaVersion string `json:"schemaVersion"`
	RunID         string `json:"runId"`
	Namespace     string `json:"namespace"`
	NamespaceUID  string `json:"namespaceUid"`
	BuildRevision string `json:"buildRevision"`
	BuildModified *bool  `json:"buildModified"`
	Outcome       string `json:"outcome"`
	Cleanup       string `json:"cleanup"`
	Phases        []struct {
		Name        string    `json:"name"`
		Expectation string    `json:"expectation"`
		Verified    bool      `json:"verified"`
		Bundle      string    `json:"bundle"`
		ImageID     string    `json:"imageId"`
		StartedAt   time.Time `json:"startedAt"`
		FinishedAt  time.Time `json:"finishedAt"`
	} `json:"phases"`
}

func ImportCases(ctx context.Context, directory string, reports []string) (Cases, error) {
	c := Cases{SchemaVersion: CasesSchema, Cases: []Case{}}
	if len(reports) == 0 || len(reports) > 12 {
		return c, errors.New("supply one to 12 explicit controller report paths")
	}
	root, err := openRoot(directory)
	if err != nil {
		return c, err
	}
	defer root.Close()
	reports = append([]string{}, reports...)
	sort.Strings(reports)
	seen := map[string]bool{}
	for _, file := range reports {
		if ctx.Err() != nil {
			return c, ctx.Err()
		}
		raw, err := readRoot(root, file)
		if err != nil {
			return c, err
		}
		var r controllerReport
		if jsoncheck.Unique(raw, 32) != nil || json.Unmarshal(raw, &r) != nil || r.SchemaVersion != "cluster-brain/scenarios/v1" || r.Outcome != "complete" || r.Cleanup != "deleted" || r.RunID == "" || r.Namespace == "" || r.NamespaceUID == "" || len(r.Phases) != 5 {
			return c, errors.New("a complete verified five-phase scenario report with successful cleanup is required")
		}
		group := hash([]string{r.RunID, r.NamespaceUID})
		if seen[group] {
			return c, errors.New("duplicate controller run selected")
		}
		seen[group] = true
		order := []string{"baseline", "incident-1", "recovered-1", "incident-2", "recovered-2"}
		for i, p := range r.Phases {
			role, state, ok := phaseInfo(p.Name)
			if !ok || p.Name != order[i] || p.Expectation != state || !p.Verified || p.StartedAt.IsZero() || p.FinishedAt.Before(p.StartedAt) || !relative(p.Bundle) || path.Base(p.Bundle) != p.Bundle {
				return c, errors.New("controller phase is unverified or inconsistent")
			}
			bundlePath := path.Join(path.Dir(file), p.Bundle)
			data, err := readRoot(root, bundlePath)
			if err != nil {
				return c, err
			}
			if jsoncheck.Unique(data, 32) != nil {
				return c, errors.New("ambiguous evidence bundle")
			}
			b, err := evidence.Decode(bytes.NewReader(data))
			if err != nil || b.Run.Mode != "evidence-only" || b.Outcome != "complete" || b.Run.Target.Kind != "Deployment" || b.Run.Target.Name != "app" || b.Run.Target.Namespace != r.Namespace || b.Run.StartedAt.Before(p.StartedAt) || b.FinishedAt.After(p.FinishedAt) || !supportsState(b, state) {
				return c, errors.New("evidence bundle does not match the reported phase")
			}
			source := SourceHash(b)
			v := Case{IncidentGroup: group, Phase: p.Name, Role: role, ExpectedState: state, BundlePath: bundlePath, FileSHA256: HashBytes(data), SourceSHA256: source, ControllerSHA256: HashBytes(raw), CollectorRevision: r.BuildRevision, CollectorModified: r.BuildModified, RuntimeImageID: p.ImageID}
			v.ID = hash([]string{group, p.Name, source})
			c.Cases = append(c.Cases, v)
		}
	}
	c.ID = hash(c)
	return c, c.Validate()
}

// These checks corroborate the coarse state from normalized evidence; they do
// not recreate the live controller's generation/probe/endpoint verification.
func supportsState(b evidence.Bundle, state string) bool {
	deployment, pod := false, false
	for _, e := range b.Evidence {
		if e.Tool != "resource_status" {
			continue
		}
		var data struct {
			Resource struct {
				Status     string                                  `json:"status"`
				Conditions []struct{ Type, Status, Reason string } `json:"conditions"`
			} `json:"resource"`
		}
		if json.Unmarshal(e.Data, &data) != nil {
			continue
		}
		if e.Target.Kind == "Deployment" && e.Target.ID() == b.Run.Target.ID() {
			deployment = (state == "healthy" && data.Resource.Status == "1/1 ready") || (state != "healthy" && data.Resource.Status == "0/1 ready")
		}
		if e.Target.Kind == "Pod" {
			switch state {
			case "healthy":
				pod = pod || data.Resource.Status == "Ready"
			case "readiness_failed":
				pod = pod || data.Resource.Status == "NotReady" && hasEvent(b, e.Target.ID(), "Unhealthy", "404")
			case "unschedulable":
				for _, cond := range data.Resource.Conditions {
					if data.Resource.Status == "Pending" && cond.Type == "PodScheduled" && cond.Status == "False" && cond.Reason == "Unschedulable" && hasEvent(b, e.Target.ID(), "FailedScheduling", "") {
						pod = true
					}
				}
			}
		}
	}
	return deployment && pod
}

func hasEvent(b evidence.Bundle, target, reason, message string) bool {
	for _, e := range b.Evidence {
		if e.Tool != "events" || e.Target.ID() != target {
			continue
		}
		var events []struct {
			Reason     string `json:"reason"`
			Message    string `json:"message"`
			ResourceID string `json:"resourceId"`
		}
		if json.Unmarshal(e.Data, &events) != nil {
			continue
		}
		for _, v := range events {
			if v.Reason == reason && v.ResourceID == target && strings.Contains(v.Message, message) {
				return true
			}
		}
	}
	return false
}

func VerifyBundle(c Case, raw []byte) (evidence.Bundle, error) {
	var b evidence.Bundle
	if HashBytes(raw) != c.FileSHA256 || len(raw) > evidence.MaxBundleBytes || jsoncheck.Unique(raw, 32) != nil {
		return b, errors.New("planned evidence file changed or is invalid")
	}
	b, err := evidence.Decode(bytes.NewReader(raw))
	if err != nil || b.Run.Mode != "evidence-only" || b.Outcome != "complete" || SourceHash(b) != c.SourceSHA256 || !supportsState(b, c.ExpectedState) {
		return b, errors.New("planned evidence identity or coarse state mismatch")
	}
	return b, nil
}

// ReadBundle pins one bounded, rooted source read to its planned identity.
func ReadBundle(directory string, c Case) ([]byte, error) {
	root, err := openRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := readRoot(root, c.BundlePath)
	if err != nil {
		return nil, err
	}
	if _, err := VerifyBundle(c, raw); err != nil {
		return nil, err
	}
	return raw, nil
}
