# Structured investigation answers

Select **Structured answer** in the assistant or set `responseFormat` to
`structured-v1` in an investigation/capture request. Omitted, empty, or `text`
keeps plain streaming responses. Configuration and per-request sharing consent
are unchanged.

```json
{
  "question": "Why is this Pod pending?",
  "target": {"kind": "Pod", "namespace": "YOUR_NAMESPACE", "name": "YOUR_POD"},
  "shareContext": true,
  "responseFormat": "structured-v1"
}
```

Output is buffered until the provider finishes, decoded, redacted, and validated.
Invalid output produces an error and no model interpretation; tool observations
and evidence remain available. There is no automatic repair, retry, or fallback
to unvalidated text. You can explicitly retry in plain mode. Both providers use
their existing JSON-generation SDK options; individual models may fail the format.

## Contract

Schema version: `cluster-brain/diagnosis/v1`.

| Field | Contract |
|---|---|
| `schemaVersion` | Exact schema version above |
| `disposition` | `assessment` or `abstained` |
| `abstentionReason` | Required nonempty text when abstained; absent/empty for assessment |
| `observations` | Up to 8 `{id,text,evidenceIds}` entries. Unique `O1`-style IDs, at most eight digits. Each observation references at least one returned evidence ID. |
| `possibleCauses` | Up to 5 `{id,text,supportingEvidenceIds,conflictingEvidenceIds,uncertainty}` entries. Unique `C1`-style IDs, at least one support reference, and explicit uncertainty. |
| `uncertainty` | 1–8 nonempty strings describing missing information or limitations |
| `nextChecks` | Up to 8 `{text,evidenceIds,scopeRequirement}` suggestions. Reference arrays may be empty. `scopeRequirement` is `current`, `additional`, or `unknown`. |

All arrays are required; use `[]` for empty arrays. Every applicable text field is
nonempty and limited to 512 UTF-8 bytes. Each reference array has at most 8 unique
IDs. `O1`/`C1` identify interpretations; `E1` identifies a tool result. Text fields
must not contain `[E1]`-style citations; those are rendered from reference arrays.

An assessment requires at least one observation but need not propose a cause.
A healthy status can be reported as an assessment with `possibleCauses: []`.
Its limitations belong in `uncertainty`; it must not include a nonempty
`abstentionReason`. Missing observations and contradictory abstention reasons now
have separate static validation errors. The prompt provides valid examples for
both branches and asks for directly supported causes; these instructions do not
replace semantic review or relax validation.
Abstention requires a reason and no possible causes; it can describe observed
symptoms or missing information. It may have no observations if nothing can be cited.

Cause support/conflicting lists cannot overlap. Unknown references are rejected.
Unavailable, disabled, not-applicable, truncated, or collection-limit evidence
cannot support or contradict a possible cause. Observations can cite those
results to describe missing information. Stale/partial evidence may still be
historically relevant; acceptance does not establish freshness.

Unknown or differently cased fields, duplicate keys (including escaped duplicates), trailing JSON,
markdown fences, missing arrays, invalid dispositions and excessive nesting fail.
Model JSON, sanitized encoded output and the readable projection each have a
16 KiB bound. Errors do not echo raw model text or keys. Structured generation
in the dashboard requests up to 1024 output tokens and reserves an additional 1024 bytes from the
heuristic evidence allowance. Provider context limits can still reject a request;
this is not exact tokenizer accounting.

## Stream, capture, and inspection

`run.responseFormat` records the effective format. Success emits one `diagnosis`
event, then a `token` containing its readable projection, then `done`. Raw model
JSON deltas are never streamed. Existing clients display the projection; the UI
additionally labels structured assessment or abstention. Text mode still streams
redacted text deltas.

Capture stores optional `bundle.diagnosis`. A completed structured bundle must
contain it, pass reference validation, and have an `answer` exactly matching its
projection. Failed runs can retain evidence without a diagnosis. Import also
validates the nested diagnosis contract. Offline inspection reports disposition
and observation/cause/check counts with a notice rather than repeating all text.
Legacy plain bundles remain readable. See [capture](investigations.md).

## Interpretation and authorization

These are model interpretations, separate from platform-derived observations.
Schema/reference validation does **not** verify that a claim follows from its
citations, identify the true cause, or measure confidence. The interface and
completion warnings disclose this limitation. Independent expected outcomes and
annotations are still needed to assess diagnostic correctness.

Next checks are never executed automatically. Scope hints are suggestions, not
authorization decisions: they cannot approve resources, enable logs, or bypass
backend policy. No command, action, or approval field exists. Rendering uses text;
model-supplied HTML is not interpreted as markup.

Live structured inference across model versions has not been verified. Current
checks use controlled providers and SDK endpoints. Valid JSON can still contain
incorrect explanations or inappropriate abstention.

The saved-snapshot CLI separately supports an explicit output budget up to 4096
tokens; see [snapshot diagnosis](snapshot-diagnosis.md). Its updated branch prompt
is recorded as `snapshot-v2`. Comparing runs requires matching prompt version
and output budget as well as evidence/model configuration. There is no automatic
response repair, branch relabeling, invented observation or model retry.
