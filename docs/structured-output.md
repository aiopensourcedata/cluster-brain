# Structured-output contract checks

The structured diagnosis contract remains `cluster-brain/diagnosis/v1`.
Responses must pass JSON, exact-field, type, size and evidence-reference checks
before they are accepted. Invalid responses are discarded and recorded as
failures. No field coercion, automatic repair or retry is performed.

## Prompt revision

New snapshot diagnoses use `snapshot-v3`. The revised shared structured prompt
distinguishes:

- Top-level `uncertainty`: a nonempty **array of strings**.
- `possibleCauses[].uncertainty`: one nonempty **string**.
- Evidence references: arrays of returned evidence IDs, including empty arrays
  where the contract permits them.

The prompt includes valid healthy, abstention and hypothetical cause-bearing
examples. The cause example is shape guidance, not cluster evidence. It does not
authorize invented causes; healthy assessments still use `possibleCauses: []`.

The previous prompt described uncertainty arrays without explicitly distinguishing
the cause field's string type, and its examples had empty cause lists. Local
fixtures demonstrate that a cause-level array is rejected. This is a plausible
formatting risk, **not a confirmed explanation** of the eight failures in the
[first fixed batch](evaluation/pilot-batch-2026-10-27.md). Those rejected bodies
were discarded and cannot be reconstructed. The original batch remains unchanged.

## Safe failure diagnostics

New shape failures retain optional `failureDetails.validation` metadata:

```json
{
  "code": "type_mismatch",
  "path": "$.possibleCauses[].uncertainty",
  "expected": "string",
  "actual": "array"
}
```

Only schema-owned paths and fixed JSON categories (`object`, `array`, `string`,
`number`, `boolean`, `null`) can appear. Array positions are represented as `[]`.
An unknown field produces `code: unknown_field` and its known containing object
path; the unknown name and value are never included. Null is not silently
converted to a string or array. Syntax, duplicate-key, depth, byte-limit and
semantic/reference failures keep their existing safe errors; not every failure
has shape metadata.

The offline report copies validated diagnostics into `attempts[].validation`.
Imports with unknown diagnostic paths/categories, inconsistent expected types,
or metadata attached to a non-validation failure are rejected. Unrestricted
validation prose and rejected output are not copied into report summaries.
Legacy results without this metadata remain readable; missing diagnostics are
not retroactively inferred. Existing result/claim identifiers remain compatible
when the optional field is absent.

## Verification and next experiment

Local tests cover valid nonempty causes, array/string confusion, null lists,
wrong reference types, unknown/private keys, case aliases, safe imported
metadata, reference validation and failure propagation through controlled SDK
responses. Historical v1/v2 plans remain inspectable; a v3 executable refuses to
execute their prompt version. They need their original executable for execution.

These tests establish contract behavior, not improved live-model reliability or
semantic accuracy. No additional paid inference is required to run them:

```sh
go test -race ./internal/diagnosis ./internal/ai ./internal/evaluation ./internal/experiments
```

The full Go race suite and `go vet ./...` passed for this change. Reprocessing
the retained 15-slot v2 batch with the new reporter produced exactly the same
report content and identifiers; all 58 original artifact hashes were unchanged.
The compatibility report was saved separately under private evaluation output.

For a later live check, build the committed v3 executable and create a **new**
plan and batch using the same case manifest and matched model/context/output
settings. Preserve the v2 result set, retain every v3 failure, and report
phase-level completion separately from human claim judgments. Do not overwrite
old results or change a plan's prompt/build pins.

The subsequent [separate v3 pilot](evaluation/pilot-v3-2026-10-27.md) recorded
15/15 accepted responses, compared with 7/15 for v2 on the same five snapshots.
That is an observed completion improvement on a development set. The 117 v3
claims remain unreviewed, with selected temporal/causal statements flagged for
scrutiny; semantic accuracy and general reliability are not established.
