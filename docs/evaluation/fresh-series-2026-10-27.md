# Fresh workload captures: 27 October 2026

Three new workload lifecycles completed on the dedicated Kubernetes 1.34.0 kind
cluster. Each verified baseline, readiness failure, recovery, scheduling failure
and final recovery, then deleted its owned namespace before the next run began.
The series produced 15 fresh evidence-only snapshots and six new injections of
the existing two fault types. No model was called.

## Implementation and provenance

The standalone runner now accepts `-repetitions 1–12`. The default one-run layout
is unchanged. Larger values save a private requested-population plan, per-run
artifacts and a `cluster-brain/scenario-series/v1` summary. Execution is sequential
and stops on failed verification/cleanup, reused run or namespace identities,
runtime-image drift or artifact errors. It does not retry or resume injections.

The runner and interpreter were built from a clean isolated local clone of
commit `6566cf8`; all three controller reports and the new interpretation plan
record `buildModified: false`. The local Helm override was left untouched.
The pinned executable hashes are retained privately. Existing v2/v3 interpreter
binaries were preserved separately before rebuilding the local CLI.

The fixture used the existing local image with runtime ID
`sha256:ee092f9d3ad853099ff395fffe7b260aa5a3c2551a9a2f0a579f524d82172c62`.
The same runtime image was verified across runs; no image was pushed or replaced.

## Live results

| Workload lifecycle | Verified phases | Injected faults | Namespace cleanup |
|---|---|---|---|
| Run 1 | 5/5 | Readiness path, no-match selector | Deleted |
| Run 2 | 5/5 | Readiness path, no-match selector | Deleted |
| Run 3 | 5/5 | Readiness path, no-match selector | Deleted |

The sequence ran from 21:15:43 to 21:17:17 UTC (about 94 seconds including setup,
observation, injection, recovery and cleanup). This is a harness execution time,
not a service-recovery or availability measurement.

Run IDs, namespaces and namespace UIDs were distinct. Each lifecycle created a
new workload and observer credentials. The post-run check observed the same
Ready node UID and the same five pre-existing namespace name/UID pairs as before
execution. No test namespace remained. No other cluster was modified.

All 15 bundles passed offline inspection and the manifest import's controller,
phase and coarse-evidence checks. The manifest contains three controller-run
groups and 15 distinct source hashes: three baselines, six incident captures and
six recovery captures. Every related-resource scope is marked partial, and 12
are also truncated. These limits are retained; verification does not imply a
complete graph or atomic, continuously fresh observations.

## Interpretation plan

A separate clean-build `snapshot-v3` plan selects DeepSeek `deepseek-flash`,
16,384 context tokens, 4,096 requested output tokens and **one response per fresh
snapshot**, for 15 planned slots. It does not multiply these cases by the earlier
three-response setting. Dry-run validation passed with all 15 slots pending,
zero invocations and no execution directory created.

This section records the capture run, which supplied fresh inputs but did not
call a model. A separate batch subsequently interpreted those inputs: v3 passed
structural validation on all 15, while a post hoc v2 batch passed on 8/15. The
fresh v3 review template contains 120 unreviewed claims. These results and their
limitations are summarized in [evaluation status](../evaluation.md); they do
not constitute semantic accuracy or claim-review scores. Controller plans and
expected outcomes remained outside model context.

## Artifacts and executed checks

Private capture artifacts:
`artifacts/scenarios/fresh-series-a5mr6i3a/`.

- `captures/series-plan.json`, `captures/series-report.json` and the three
  `captures/run-00N/` directories retain requested and actual lifecycle results.
- `cluster-before.json`, `cluster-after.json` retain the bounded identity/readiness
  checks; `execution-metadata.json` records the runner hash and successful exit.
- `command.stdout` and `command.stderr` retain the actual command result.

Private interpretation preparation:
`artifacts/evaluations/fresh-validation-hc48dwhd/` contains `cases.json`,
`plan.json`, `dry-run.json` and `validation-summary.json`.

The full Go race suite, `go vet ./...`, clean runner/interpreter builds,
three-run live lifecycle, all 15 offline inspections, manifest import,
cross-run identity/image checks, final node/namespace checks, plan dry run and
private-file permission checks passed. An initial race run hit the old
one-second fake-client success-test deadline. Its test-only budget was increased
to five seconds; the subsequent full suite passed. Production deadlines and
verification assertions were unchanged.

Raw snapshots and private controller artifacts remain Git-ignored and excluded
from Docker context. Only this sanitized record and workflow code/docs are
published. See [scenario usage](../scenarios.md) and
[security boundaries](../security/scenarios.md).

## Limits and next work

These are independently re-created workload identities, not proof of statistical
independence. Runs share one cluster, image, application and fixed phase order.
They add injections, not fault types or application diversity. The harness uses
fresh controller/observer reads, but exported snapshots are bounded and not atomic.

The prompt was frozen before these captures. Evaluating them separately can
check behavior beyond the original saved development snapshots, but the same
scenario family still limits generalization. Keep results separate from the
development batch and avoid tuning on the new outputs before reporting them.
Independent human judgments, additional faults/applications, missing-data cases,
matched baseline/retrieval comparisons and resource-overhead measurements remain.
