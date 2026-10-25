package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/policy"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
	"github.com/aiopensourcedata/cluster-brain/internal/tools"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func (s *Service) collectEvidence(ctx context.Context, p policy.Principal, r Investigation, scope tools.Scope, plan, known []string, budget int, emit Emit) (out []tools.Evidence, resultErr error) {
	calls := planCalls(r, scope, plan)
	maxCalls := r.MaxToolCalls
	if maxCalls == 0 {
		maxCalls = 23
	}
	started := time.Now()
	report := evidence.Retrieval{Strategy: r.strategy(), ByteBudget: budget, MaxToolCalls: maxCalls, Records: []evidence.RetrievalRecord{}, StopReason: "completed"}
	out = []tools.Evidence{}
	defer func() {
		report.PlannedCalls = len(calls)
		report.EvidenceBytes = jsonSize(out)
		report.ElapsedMillis = time.Since(started).Milliseconds()
		if err := emit("retrieval", report); resultErr == nil && err != nil {
			resultErr = err
		}
	}()
	marker := tools.Evidence{Tool: "collection_limits", Target: safeTarget(r.Target, known), CollectedAt: time.Now().UTC(), Source: "platform-collector", Data: json.RawMessage(`{"status":"truncated","reason":"Evidence omitted by collection limits; inspect retrieval records"}`)}
	fits := func(items []tools.Evidence) bool {
		marker.ID = fmt.Sprintf("E%d", len(items)+1)
		withMarker := append(append([]tools.Evidence{}, items...), marker)
		return jsonSize(withMarker) <= budget
	}
	if !fits(out) {
		report.StopReason = "evidence_budget"
		for _, call := range calls {
			report.Records = append(report.Records, omittedCall(call, "evidence_budget", known))
		}
		return out, errors.New("evidence budget cannot hold collection metadata; shorten the question or increase the context budget")
	}
	hasOmissions := false
	statusVersions := map[string]string{}
	revalidated := map[string]bool{}
	for index := 0; index < len(calls); index++ {
		call := calls[index]
		if err := ctx.Err(); err != nil {
			report.StopReason = "cancelled"
			for _, pending := range calls[index:] {
				report.Records = append(report.Records, omittedCall(pending, "cancelled", known))
			}
			return out, err
		}
		if report.AttemptedCalls >= maxCalls {
			hasOmissions = true
			collectionLimit(&report, "tool_call_limit")
			report.Records = append(report.Records, omittedCall(call, "tool_call_limit", known))
			continue
		}
		// Reserve enough space for a minimal entry and the final limit marker.
		minimal := tools.Evidence{ID: fmt.Sprintf("E%d", len(out)+1), Tool: call.name, Target: safeTarget(call.target, known), CollectedAt: time.Now().UTC(), Data: json.RawMessage(`{"status":"truncated"}`)}
		if !fits(append(append([]tools.Evidence{}, out...), minimal)) {
			hasOmissions = true
			collectionLimit(&report, "evidence_budget")
			report.Records = append(report.Records, omittedCall(call, "evidence_budget", known))
			continue
		}
		if err := emit("progress", map[string]string{"message": "Collecting " + call.name + " for " + call.target.Kind + "/" + sanitize.Text(call.target.Name, known...)}); err != nil {
			report.StopReason = "stream_error"
			for _, pending := range calls[index:] {
				report.Records = append(report.Records, omittedCall(pending, "stream_error", known))
			}
			return out, err
		}
		record := evidence.RetrievalRecord{Attempted: true, Tool: call.name, Target: safeTarget(call.target, known), SelectionReason: call.reason, Outcome: "included"}
		callStarted := time.Now()
		report.AttemptedCalls++
		var e tools.Evidence
		var err error
		if r.IncludeRelated {
			e, err = s.registry.ExecuteInScope(ctx, p, call.name, call.target, scope, r.IncludeLogs, known...)
		} else {
			e, err = s.registry.ExecuteForUID(ctx, p, call.name, call.target, scope.UIDs[call.target.ID()], r.IncludeLogs, known...)
		}
		record.ElapsedMillis = time.Since(callStarted).Milliseconds()
		if ctx.Err() != nil {
			record.Outcome, record.ErrorCode = "cancelled", "cancelled"
			report.Records = append(report.Records, record)
			report.StopReason = "cancelled"
			for _, pending := range calls[index+1:] {
				report.Records = append(report.Records, omittedCall(pending, "cancelled", known))
			}
			return out, ctx.Err()
		}
		if err != nil {
			record.Outcome, record.ErrorCode = "failed", toolErrorCode(err)
			e = tools.Evidence{Tool: call.name, Target: call.target, CollectedAt: time.Now().UTC(), Data: json.RawMessage(`{"status":"unavailable","reason":"Tool failed, the resource changed, or permission was denied"}`)}
		}
		// Re-read status once if another tool observes a different target version.
		// The expected UID never changes; revalidation cannot expand authorization.
		if r.strategy() == Priority && err == nil && e.Version != "" {
			previous := statusVersions[call.target.ID()]
			if call.name == "resource_status" {
				statusVersions[call.target.ID()] = e.Version
			} else if previous != "" && previous != e.Version && !revalidated[call.target.ID()] && len(calls) < evidence.MaxRetrievalRecords {
				revalidated[call.target.ID()] = true
				next := toolCall{"resource_status", call.target, "version_revalidation"}
				calls = append(calls[:index+1], append([]toolCall{next}, calls[index+1:]...)...)
			}
		}
		e.ID, e.Target = fmt.Sprintf("E%d", len(out)+1), safeTarget(e.Target, known)
		record.ReturnedBytes = jsonSize(e)
		report.ReturnedBytes += record.ReturnedBytes
		var state struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(e.Data, &state) == nil && state.Status == "truncated" {
			record.Outcome, record.OmissionReason = "truncated", "tool_output_limit"
			hasOmissions = true
			collectionLimit(&report, "tool_output_limit")
		}
		if !fits(append(append([]tools.Evidence{}, out...), e)) {
			e.Data = json.RawMessage(`{"status":"truncated","reason":"Evidence byte budget reached"}`)
			e.Notice = "Original tool data omitted by collection limits"
			record.Outcome, record.OmissionReason = "truncated", "evidence_budget"
			hasOmissions = true
			collectionLimit(&report, "evidence_budget")
		}
		if !fits(append(append([]tools.Evidence{}, out...), e)) {
			record.Outcome, record.OmissionReason = "omitted", "evidence_budget"
			report.Records = append(report.Records, record)
			continue
		}
		record.EvidenceID, record.IncludedBytes = e.ID, jsonSize(e)
		out = append(out, e)
		report.Records = append(report.Records, record)
		if err := emit("evidence", e); err != nil {
			report.StopReason = "stream_error"
			return out, err
		}
	}
	if hasOmissions {
		marker.ID = fmt.Sprintf("E%d", len(out)+1)
		out = append(out, marker)
		if err := emit("evidence", marker); err != nil {
			report.StopReason = "stream_error"
			return out, err
		}
	}
	return out, nil
}

func safeTarget(target tools.Target, known []string) tools.Target {
	target.Name = sanitize.Text(target.Name, known...)
	target.Namespace = sanitize.Text(target.Namespace, known...)
	return target
}

func omittedCall(call toolCall, reason string, known []string) evidence.RetrievalRecord {
	return evidence.RetrievalRecord{Tool: call.name, Target: safeTarget(call.target, known), SelectionReason: call.reason, Outcome: "omitted", OmissionReason: reason}
}

func jsonSize(value any) int { raw, _ := json.Marshal(value); return len(raw) }

func collectionLimit(report *evidence.Retrieval, reason string) {
	if report.StopReason == "completed" {
		report.StopReason = reason
	} else if report.StopReason != reason {
		report.StopReason = "multiple_limits"
	}
}

func toolErrorCode(err error) string {
	switch {
	case errors.Is(err, tools.ErrForbidden), apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return "forbidden"
	case errors.Is(err, tools.ErrScopeChanged):
		return "scope_changed"
	case errors.Is(err, tools.ErrNotFound), apierrors.IsNotFound(err):
		return "not_found"
	default:
		return "tool_failed"
	}
}
