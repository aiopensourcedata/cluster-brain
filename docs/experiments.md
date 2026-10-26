# Fixed cases and planned snapshot invocations

Freeze cases and configuration **before** new model calls. This makes missing
results visible without treating retries or saved phase snapshots as independent
incidents. These commands are local CLI operations; the dashboard and Kubernetes
permissions are unchanged. No model requests occur during manifest creation or
reporting.

## Freeze the pilot cases

Build the CLI from the revision you intend to use, preferably in a clean checkout:

```sh
make build
mkdir -p artifacts/evaluations
CB_PLAN_DIR=$(mktemp -d artifacts/evaluations/planned-pilot-XXXXX)
./bin/investigation case-manifest \
  -root artifacts/scenarios \
  -report run-001/report.json \
  -out "$CB_PLAN_DIR/cases.json"
```

The initial importer supports the existing five-phase scenario controller:
baseline, readiness failure, recovery, unschedulable Pod, recovery. It requires a
complete report, five verified phases and successful namespace cleanup. Capture
times, target and coarse normalized Deployment/Pod/event observations must
corroborate the reported phase. This does not repeat the controller's live probe,
generation, endpoint or cleanup verification. Controller assertions remain
trusted local inputs.

Add another explicit `-report relative/path/report.json` for another controller
run. At most 12 reports and 64 cases are accepted. Sources must be regular files
under the supplied root; relative traversal and symlink components are refused.
Each source is limited to 2 MiB. Duplicate runs or decoded snapshot hashes are
refused. The manifest records controller/capture hashes, incident-group IDs,
phase roles, expected states and available collector/image provenance. Separate
controller runs remain separate groups. Five phases from one run remain one
group; they include two faults and healthy controls.

## Freeze a run plan

```sh
./bin/investigation run-plan \
  -cases "$CB_PLAN_DIR/cases.json" \
  -provider deepseek -model deepseek-flash \
  -context-tokens 16384 -max-output-tokens 4096 \
  -repetitions 3 -allow-paid-models \
  -out "$CB_PLAN_DIR/plan.json"
```

Choose a model ID available to your account. This command does not check account
availability or call the provider. Other supported providers use the same plan
format; use `-endpoint` for an explicit HTTPS origin or loopback HTTP origin.
Settings contain no API key. Direct OpenAI and DeepSeek plans require the paid
policy flag. Runtime consent is still required for every execution.

Three repetitions over five snapshots produce **15 planned model responses**,
not 15 independently injected incidents. Repetitions are bounded to 1–20 and
total slots to 512. The current strategy is `fixed-context-v1`: no live retrieval,
automatic retries, repair calls or agent comparison. A [resumable sequential
runner](batch-runner.md) can execute the planned slots.

The plan pins provider, endpoint, requested model, paid policy, context/output
budgets, prompt version, cases, repetition order and executable provenance. It
records revision, modified-build state and SHA-256 of the exact CLI executable.
Do not rebuild or replace that binary after planning. A changed executable or
snapshot is refused before a provider call. Keep the executable privately if you
need to rerun the same plan. A source revision alone does not reproduce compiler
or dependency bytes. Historical plans can be inspected offline, but the running
CLI only executes its implemented prompt version.

Modified builds are refused by default. `-allow-modified-build` explicitly permits
one; the exact executable is still pinned. Prefer a clean, committed build for
comparisons. This option does not establish what the modifications were, and
collector provenance remains separate from inference provenance.

## Execute one planned slot

Inspect `plan.json`: select a `slots[]` entry and find its `caseId` in
`cases.cases[]`. That case's `bundlePath` is relative to the original source root.
For example, obtain the first slot and its matching file:

```sh
CB_SLOT=$(python3 -c 'import json,sys; p=json.load(open(sys.argv[1])); print(p["slots"][0]["id"])' "$CB_PLAN_DIR/plan.json")
CB_CASE=$(python3 -c 'import json,sys; p=json.load(open(sys.argv[1])); s=p["slots"][0]; print(next(c["bundlePath"] for c in p["cases"]["cases"] if c["id"]==s["caseId"]))' "$CB_PLAN_DIR/plan.json")
mkdir -p "$CB_PLAN_DIR/results"
```

The following command **performs paid inference** and sends saved cluster evidence
to DeepSeek. Use an existing private credential file; never commit credentials:

```sh
./bin/investigation diagnose \
  -plan "$CB_PLAN_DIR/plan.json" -slot "$CB_SLOT" \
  -in "artifacts/scenarios/$CB_CASE" \
  -key-file /path/to/private/deepseek-key \
  -allow-paid-models -share-context \
  -out "$CB_PLAN_DIR/results/$CB_SLOT.json"
```

Provider/model/endpoint/context/output overrides are forbidden in planned mode.
The paid-consent flag must match the frozen policy. Sharing consent remains
explicit. Output is private (`0600`) and never overwrites an existing file. A
failed response is retained when the diagnosis layer produces a result; failures
before that point may leave no artifact. Preserve stderr separately if tracking
such failures. Do not silently replace a failed result with a retry: use a new
filename and retain both. Reusing a slot is reported as a repeated slot.

Only the original sanitized evidence projection enters the model prompt.
Manifest expectations, controller reports, case/slot/plan IDs and source paths
are not sent. Plan bindings and endpoint/binary hashes are added to the saved
result envelope after inference. Source hashes fingerprint decoded bundles;
file hashes additionally pin exact bytes. Credentials remain runtime inputs.

## Report planned coverage

```sh
./bin/investigation report \
  -dir "$CB_PLAN_DIR/results" -plan "$CB_PLAN_DIR/plan.json" \
  -require-plan-coverage \
  -out "$CB_PLAN_DIR/coverage.json"
```

The optional `planCoverage` object records expected/recorded slots, missing and
repeated slot IDs, unplanned attempts, incompatible bindings and per-slot first
outcome/eventual structural completion. A valid failed response counts as a
recorded slot. Incompatible source/configuration bindings do not count. Untagged
historical results are never retroactively assigned to slots. Unplanned attempts
remain visible but do not fill coverage gaps.

With `-require-plan-coverage`, missing or repeated slots produce a nonzero exit
after saving the report. Incompatible bindings always produce a nonzero exit.
An empty result directory also produces a saved report and nonzero exit. Omit the
coverage gate for partial-progress reports with valid attempts. All results,
including failed and unplanned attempts, stay in the main report counts; use the
coverage section to assess the planned population. Human claim review remains
separate; see [evaluation](evaluation.md).

## Contracts and limits

- Case schema: `cluster-brain/case-manifest/v1`; run schema:
  `cluster-brain/run-plan/v1`. IDs are SHA-256 over canonical Go-encoded typed
  structures, with self IDs empty when computing the manifest/plan ID. Plan
  slots derive from plan ID, case ID and repetition. Exported DTOs live in
  `internal/experiments`.
- The optional diagnosis envelope adds `planId`, `slotId`, `binarySha256`,
  `endpointSha256` and `paidModelsAllowed`. Cohorts include available provenance;
  unplanned legacy identifiers remain compatible. Endpoint hashes do not conceal
  common public origins. Plans contain the configured endpoint in clear text.
- Digests detect modifications relative to trusted local files; they are not
  signatures, proof of a provider request, or authenticated ground truth. An
  owner can rewrite files and recompute hashes. Keep original inputs and outputs.
- Requested model aliases may change server-side. Routed model, actual usage,
  cost and provider seed are not established by this workflow. Exact binary and
  context pins do not make model responses deterministic.
- Private artifacts are ignored under `artifacts/evaluations/` and excluded from
  Docker build context. Manifest paths and provenance can reveal operational
  details; inspect before sharing. No artifacts are published automatically.

The [batch runner](batch-runner.md) adds a durable local intent ledger and resume
checks to this fixed inventory and single-slot execution boundary. Broader
independently reproduced faults and controlled retrieval comparisons remain work.
