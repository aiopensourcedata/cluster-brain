package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
)

func (s *Service) Preview(p policy.Principal, target tools.Target) (json.RawMessage, error) {
	scope, err := s.registry.Scope(p, target, true)
	if err != nil {
		return nil, err
	}
	_, key := s.snapshot()
	return scope.Public(append(append([]string{}, s.known...), key)...)
}
func (s *Service) investigationScope(p policy.Principal, r Investigation) (tools.Scope, error) {
	scope, err := s.registry.Scope(p, r.Target, r.IncludeRelated)
	if err != nil {
		return scope, err
	}
	if r.IncludeRelated && scope.Version != r.ScopeVersion {
		return scope, tools.ErrScopeChanged
	}
	return scope, nil
}
func (s *Service) collectEvidence(ctx context.Context, p policy.Principal, r Investigation, scope tools.Scope, plan, known []string, budget int, emit Emit) ([]tools.Evidence, error) {
	type call struct {
		name   string
		target tools.Target
	}
	calls := []call{}
	if !r.IncludeRelated {
		for _, name := range plan {
			calls = append(calls, call{name, r.Target})
		}
	} else {
		// Status for every approved resource takes priority over optional tool output.
		for _, resource := range scope.Resources {
			calls = append(calls, call{"resource_status", tools.Target{Kind: resource.Kind, Namespace: resource.Namespace, Name: resource.Name}})
		}
		calls = append(calls, call{"related_resources", r.Target})
		for _, name := range plan {
			if name == "resource_status" || name == "related_resources" {
				continue
			}
			for _, resource := range scope.Resources {
				target := tools.Target{Kind: resource.Kind, Namespace: resource.Namespace, Name: resource.Name}
				if name == "rollout" && target.Kind != "Deployment" || name == "logs" && target.Kind != "Pod" || name == "metrics" && target.Kind != "Pod" && target.Kind != "Node" {
					continue
				}
				if name == "recent_changes" && target != r.Target {
					continue
				}
				calls = append(calls, call{name, target})
			}
		}
	}
	evidence := []tools.Evidence{}
	for _, call := range calls {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(evidence) > 0 && (len(evidence) >= 23 || budget <= 512) {
			break
		}
		if err := emit("progress", map[string]string{"message": "Collecting " + call.name + " for " + call.target.Kind + "/" + sanitize.Text(call.target.Name, known...)}); err != nil {
			return nil, err
		}
		var e tools.Evidence
		var err error
		if r.IncludeRelated {
			e, err = s.registry.ExecuteInScope(ctx, p, call.name, call.target, scope, r.IncludeLogs, known...)
		} else {
			e, err = s.registry.ExecuteForUID(ctx, p, call.name, call.target, scope.UIDs[call.target.ID()], r.IncludeLogs, known...)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			e = tools.Evidence{Tool: call.name, Target: call.target, CollectedAt: time.Now().UTC(), Data: json.RawMessage(`{"status":"unavailable","reason":"Tool failed, the resource changed, or permission was denied"}`)}
		}
		e.ID = fmt.Sprintf("E%d", len(evidence)+1)
		// Ensure target identifiers are redacted in both emitted and model evidence.
		redacted := e.Target
		redacted.Name = sanitize.Text(redacted.Name, known...)
		redacted.Namespace = sanitize.Text(redacted.Namespace, known...)
		e.Target = redacted
		if len(e.Data) > budget {
			e.Data = json.RawMessage(`{"status":"truncated","reason":"Total context budget reached"}`)
		}
		budget -= len(e.Data) + 256
		evidence = append(evidence, e)
		if err := emit("evidence", e); err != nil {
			return nil, err
		}
	}
	if len(evidence) < len(calls) && len(evidence) > 0 {
		e := tools.Evidence{ID: fmt.Sprintf("E%d", len(evidence)+1), Tool: "collection_limits", Target: tools.Target{Kind: r.Target.Kind, Namespace: sanitize.Text(r.Target.Namespace, known...), Name: sanitize.Text(r.Target.Name, known...)}, CollectedAt: time.Now().UTC(), Data: json.RawMessage(`{"status":"truncated","reason":"Additional tool calls omitted by the context or 24-evidence limit"}`)}
		evidence = append(evidence, e)
		if err := emit("evidence", e); err != nil {
			return nil, err
		}
	}
	return evidence, nil
}
