# Budgeted evidence retrieval

Investigations support two collection strategies through the API and capture CLI.
The existing dashboard uses the default strategy. AI remains optional; these
settings do not affect ordinary inventory, findings, or topology browsing.

## Strategies

| Strategy | Behavior |
|---|---|
| `status-first-v1` (default) | Keeps the existing candidate order: root-only tools in selected order, or approved resource statuses followed by relationships and selected tools. |
| `priority-v1` (opt-in) | Prioritizes root status, peers needing attention, one available healthy comparison peer, warning/health checks, other statuses, and optional relationships/rollout/metrics/logs. |

Priority ordering uses the approved inventory summaries. Failed/Pending/NotReady,
selected container failure states, reconciling workloads, and missing ready
replicas receive attention. Ready/completed resources or workloads with matching
ready/desired replicas can provide comparison evidence. Unknown or merely
observed resources are not declared healthy. Ties use resource ID and tool name;
changing input order does not change the priority order for the same candidates.

Priority collection adds bounded `events` and `health_findings` checks for the
root and peers needing attention, even if the model did not select those tools.
These are existing authorized tools. It cannot select arbitrary tools, expand
the reviewed target set, or enable logs without consent. A healthy comparison
resource does not establish or disprove an application-level cause.

The default strategy retains its ordering; byte accounting is now stricter for
both strategies, so it may collect fewer entries than earlier builds. No diagnostic
quality or performance advantage is claimed for either strategy yet.

## Request controls

Add these optional fields to `POST /api/v1/ai/chat` or a capture request file:

```json
{
  "question": "Why is this Pod pending?",
  "target": {"kind": "Pod", "namespace": "YOUR_NAMESPACE", "name": "YOUR_POD"},
  "shareContext": true,
  "includeRelated": false,
  "includeLogs": false,
  "retrievalStrategy": "priority-v1",
  "evidenceBudgetBytes": 4096,
  "maxToolCalls": 12
}
```

Use [capture and offline inspection](investigations.md) to save the result.
For related resources, review the scope and supply its `scopeVersion` as before.
The strategy and budget controls never approve additional scope.

- `retrievalStrategy`: omitted/empty means `status-first-v1`; unknown names fail.
- `evidenceBudgetBytes`: 512–32768, or omitted/zero for the computed allowance.
  This can reduce but cannot increase the allowance derived from the configured
  context setting and bounded question/history. Inspect `retrieval.byteBudget`
  for the effective value.
- `maxToolCalls`: 1–23, or omitted/zero for 23. Failed calls, discarded results,
  and version rechecks count. Unattempted omissions do not.

The byte limit covers the entire compact JSON evidence array: target/provenance
metadata, escaped data, separators, and the collection-limit marker. This is
byte accounting, not measured model tokens or a guarantee about tokenizer size.
Providers can still reject a request for their own context limits.

The collector reserves room for a marker and caps evidence at 24 entries. A
result that cannot fit is reduced to explicit truncated evidence when possible;
otherwise it is omitted. Calls whose minimal entry cannot fit are skipped.
Smaller later results can still fit. If even the marker cannot fit, collection
fails with an explicit error instead of exceeding the byte budget.

## Bounded version rechecks

If priority collection observes a different target version after its status read,
it schedules at most one additional status read for that target. This read uses
the original approved UID, existing authorization, and the same call/byte limits.
Its selection reason is `version_revalidation`. It can itself be omitted when a
limit is exhausted. Continued version churn does not produce unlimited retries.
Tool output is also discarded if a post-read cache check detects target UID
replacement during collection. This cannot make upstream log access atomic.

Versions are compared only for inequality, never numerically or as timestamps.
Both observations remain visible: the collector does not silently choose a
winner or rewrite already-streamed evidence. A recheck reads the informer cache;
it is not a synchronous Kubernetes API refresh or an atomic snapshot. Missing
observation times do not trigger endless cache rereads. Metrics refresh remains
independent, and stale metrics are not repeatedly fetched by this strategy.

## Collection records

After collection, the stream emits one `retrieval` report. Capture stores it as
optional `bundle.retrieval`, and offline inspection returns it unchanged. Older
bundles remain readable and do not gain invented measurements.

| Field | Meaning |
|---|---|
| `strategy`, `byteBudget`, `maxToolCalls` | Effective strategy and limits |
| `plannedCalls` | Candidates including any scheduled version rechecks |
| `attemptedCalls` | Actual registry invocations, including failures/cancellation |
| `evidenceBytes` | Exact compact JSON byte length of the final evidence array |
| `returnedBytes` | Sum of sanitized result-entry sizes before collection truncation; failed tools use a platform unavailable entry |
| `elapsedMillis` | Collection duration only; excludes model planning and answer generation |
| `stopReason` | `completed`, `evidence_budget`, `tool_call_limit`, `tool_output_limit`, `multiple_limits`, `cancelled`, or `stream_error` |
| `records` | Ordered tool/target, selection reason, attempt flag, outcome, omission/error codes, evidence reference, byte sizes and invocation duration |

Record outcomes are `included`, `failed`, `truncated`, `omitted`, or `cancelled`.
Failed invocations may still supply an unavailable evidence entry. `completed`
means collection visited its candidates, not that every tool or diagnosis
succeeded. Summed entry sizes exclude array separators and the synthetic marker;
`evidenceBytes` includes both. No upstream wire-byte or provider token count is
inferred. Reports contain no raw error strings, prompts, API keys, or endpoints.

At most 128 records are accepted. Bundle validation checks evidence references,
effective limits, byte totals and attempt counters. A canceled/disconnected run
may lack a usable terminal report; capture's existing incomplete-stream rules
still apply. A later provider failure retains the completed collection record.
