# Resumable snapshot batches

`investigation run-batch` executes a fixed run plan sequentially. It saves each
slot's intent before invoking diagnosis, retains failures, and resumes pending
slots without repeating recorded or uncertain invocations. No Kubernetes access
or cluster changes are involved.

## Prepare and preview

Use the [evaluation guide](../evaluation/README.md) and
[planned snapshot runs](evaluation.md#planned-snapshot-runs) to create a plan
with the **same CLI executable** you will run. Updating or rebuilding the CLI
requires a new plan; existing plans and results remain inspectable. Do not edit
an old plan's build pin to make it execute. The manifest can be reused unchanged
when its original snapshot files are still available.

With `CB_PLAN_DIR` pointing to that new plan directory:

```sh
./bin/investigation run-batch \
  -plan "$CB_PLAN_DIR/plan.json" \
  -root artifacts/scenarios \
  -dir "$CB_PLAN_DIR/execution" \
  -dry-run
```

Use a new `execution` path: the runner creates it with mode `0700`. Its parent
must already exist. A dry run does not create it, read credentials, contact a
provider, or repair a ledger. It validates the plan, exact executable, source
identities and any existing ledger/results. Credential and context-budget checks
run before real execution; a dry run does not establish provider availability or
successful authentication. An existing batch must have a valid runner layout;
an unrelated or empty manually created directory is not a preview of a new batch.

The JSON summary lists each slot and counts `pending`, `complete`, `failed`,
`uncertain` and `unrecorded` states. `executed` counts invocation callbacks
dispatched by this command, not proven provider requests. `recovered` counts
validated saved results whose missing finish record was repaired by this command.
`inventoryComplete` becomes true only after all existing slots have been checked.
A partial summary after a validation error is not a complete inventory; check
this flag, the exit status and stderr.

## Execute and resume

For a DeepSeek plan, this command **sends saved cluster evidence to DeepSeek and
can incur charges**. Start with one new slot:

```sh
./bin/investigation run-batch \
  -plan "$CB_PLAN_DIR/plan.json" \
  -root artifacts/scenarios \
  -dir "$CB_PLAN_DIR/execution" \
  -key-file /path/to/private/deepseek-key \
  -share-context -allow-paid-models \
  -max-slots 1
```

Repeat the command with a larger `-max-slots` (or omit it) to continue. The limit
counts **new** invocations in that command, not the total completed so far. It is
bounded to 1–512; default 512 covers the largest supported plan. For free-only
OpenRouter or local Ollama plans, omit `-allow-paid-models`; Ollama does not
require a key file. Execution's paid flag must match the plan. Sharing consent
is required every time. Configuration overrides are not accepted.

All sources receive local snapshot/credential/budget validation before any call.
Each case is read and checked again immediately before its intent is saved; the
invocation receives those pinned bytes. Existing results are validated against
their plan, slot, source, configuration and ledger digest before new slots run.
Each provider invocation retains its existing 120-second deadline. There is one
active invocation, no automatic retries, and no automatic output-budget changes.

The runner continues after retained generation/validation failures and server
errors. It pauses after HTTP 3xx/4xx responses, including model/parameter
rejection, invalid credentials, billing problems and rate limits. Inspect the
saved failure and fix external configuration or wait before explicitly resuming.
The failed slot is still skipped. Local failures that leave no result stop the
command and are recorded as `unrecorded`. There is no automatic backoff loop.

An intentional `-max-slots` stop with remaining pending slots can exit zero.
Retained failures, uncertain/unrecorded slots, cancellation and integrity errors
produce a nonzero exit. A nonzero exit does not imply results were discarded.
Ctrl+C cancels the current provider request and stops subsequent dispatch; a
failed cancellation artifact is saved where possible. Retain the entire batch.

## Crash handling and local ledger

The directory contains:

```text
execution/
  plan.json       # private copy of the fixed plan
  runner.lock     # persistent inode; OS lock releases on process exit
  ledger/         # immutable per-slot intent and finish JSON records
  results/        # one private snapshot-diagnosis file per recorded slot
```

Ledger schema: `cluster-brain/batch-ledger/v1`; stdout summary:
`cluster-brain/batch-summary/v1`. Events contain only plan/slot identifiers,
timestamps, state, result digest/outcome and a recovery marker. No credentials,
provider bodies, raw callback errors or model claims are written to the ledger.
Diagnosis evidence and answers remain in private result files. Files use `0600`
and exclusive creation. Intents and finish records are synced with their
directories; results are synced before recording their digest.

| Retained state | Resume behavior |
|---|---|
| No intent or result | Invoke once when selected |
| Valid result and matching finish record | Skip, including failed responses |
| Intent and valid result, missing finish record | Repair finish record, skip provider call |
| Intent without result or finish | Mark uncertain in the summary; skip |
| Intent and unrecorded finish, no result | Skip; the invocation saved no result |
| Partial, changed, deleted, orphan or incompatible artifact | Refuse further execution |

A crash between saving intent and receiving a response cannot establish whether
the provider ran or charged the request. Uncertain slots are never retried
automatically. Inspect original artifacts and provider records; there is no
force-retry flag or automatic claim of exactly-once remote execution. If further
attempts are warranted, retain the original batch and create a separately
documented plan/batch. Do not merge away earlier failures or count another
response as another independent incident.

This runner requires Unix advisory file locks and a trusted local filesystem
that supports file/directory sync. Use one batch directory per plan; cooperating
runners cannot execute the same directory concurrently. Do not delete the lock,
edit ledger files, copy single results into a batch, or run manual `diagnose`
commands into its results directory. Another directory for the same plan can
make additional calls: the lock is local, not a global provider idempotency key.
Filesystem failures, malicious owners and manual ledger deletion are outside the
resume guarantee. Hashes and self-reported events are not authenticated proof of
requests or model quality.

## Report and review

Scan **only `results/`**, keeping ledger files outside the bounded result scanner:

```sh
./bin/investigation report \
  -dir "$CB_PLAN_DIR/execution/results" \
  -plan "$CB_PLAN_DIR/plan.json" \
  -require-plan-coverage \
  -out "$CB_PLAN_DIR/coverage.json"
```

Use a new output filename for subsequent reports. Failed responses count as
recorded slots; missing artifacts remain missing in coverage even if the batch
ledger tracks an uncertain or unrecorded invocation. The ledger and coverage
answer different questions. Coverage alone does not imply successful diagnosis
or semantic accuracy. Apply [independent claim review](evaluation.md) separately.
Repetitions reuse the same observations, and manifest expectations remain outside
the model prompt.
