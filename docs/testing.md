# Testing

## Local checks

```sh
go test -race ./...
go vet ./...
make build
cd apps/web
npm ci
npm run build
npm run format:check
```

Go tests cover inventory synchronization and shutdown, graph relationships, authorization, provider isolation, log bounds/redaction, consent, evidence, rate limits, and cancellation. They use Kubernetes test clients and HTTP test servers; no running cluster or model is required.

`cmd/investigation` tests exercise capture and offline inspection through the
authenticated API, real tool registry, and Ollama SDK against a controlled HTTP
provider. They cover terminal provider failures, private files, overwrite refusal,
consent, redirects, authentication and incomplete streams. `internal/evidence`
tests cover schema validation, bounds, provenance and structural inspection.
These are controlled integration checks, not live incident or accuracy results.

Freshness checks cover unknown source times, sample/collection age separation,
explicit assessment clocks and threshold boundaries, invalid windows/future
timestamps, unavailable results, and UID/version/status conflicts. Tool and
orchestration tests replace the root during planning to verify that cached
replacement content is not shared. A controlled Metrics API test verifies sample
timestamp/window propagation and collector shutdown. No live metrics installation
or incident scenario is implied by these checks.

Retrieval tests compare deterministic candidate ordering under the same approved
scope and budgets, check exact serialized evidence bounds, denied access,
oversized outputs, cancellation, stream failures and bounded version rechecks
during continued churn. API tests reject invalid options before streaming.
CLI integration covers both strategies and preserves reports across provider
failures. Import tests reject inconsistent byte/attempt accounting and invalid
evidence references. These checks do not measure diagnostic quality or strategy
performance on live incidents.

The related-investigation browser fixture includes additive `run` and `retrieval`
events to verify that existing chat rendering and child inspection still work.

Structured answer checks cover bounded/strict JSON, duplicate and unknown fields,
missing references, unavailable causal support, redaction, abstention and readable
projection consistency. Service tests verify buffering, cancellation and delivery
failure without unvalidated output. HTTP tests use the official Ollama SDK against
a controlled endpoint for assessment, abstention and malformed output; capture
keeps the evidence on rejection. The CLI round-trips structured bundles, and
browser fixtures cover both plain and structured interpretation flows. These are
format/integration checks, not diagnostic accuracy or live model evaluations.

`internal/scenarios` uses controlled Kubernetes clients to test healthy/fault/
recovery transitions, matching event/endpoint UIDs, explicit cluster guards,
failure/timeout/cancellation, observer authorization refusal and identity-guarded
cleanup. A controlled HTTP test verifies that the observer never inherits admin
credentials or exec plugins. These tests simulate controller outputs and do not
verify real scheduler/kubelet behavior. See [incident checks](scenarios.md) for
fixture image commands, artifact format and the first successful live kind run.

Snapshot diagnosis tests cover explicit sharing consent, field projection,
credential redaction, unchanged source captures, context/output limits, reference
validation, abstention, cancellation and private failure results. CLI integration
uses the real Ollama SDK with controlled HTTP responses and verifies exclusive
output creation and compact-input fingerprints. These tests do not establish
live model compatibility or diagnostic correctness. See
[snapshot diagnosis](snapshot-diagnosis.md).

Two subsequent live snapshot interpretations with Ollama 0.12.10 / `gemma3:1b`
and zero reported VRAM allocation reached the 120-second limit. Failed results
were preserved with clean build provenance. This verifies timeout recording,
not successful live structured interpretation; see the linked executed checks.

Browser fixtures for sign-in, themes/layouts, provider settings, health findings, resource metrics and related investigations need only the Vite dev server:

```sh
# With npm run dev running on its default port:
CB_TEST_URL=http://127.0.0.1:5173 npm run test:e2e -- provider-settings.spec.ts health.spec.ts metrics.spec.ts related-investigation.spec.ts auth.spec.ts interface.spec.ts
```

The Go adapter tests exercise the official SDK with controlled HTTP responses, including free-price routing, credential isolation, rate limits, cancellation and incomplete streams. To check the live public catalog without a key or cluster data:

```sh
CB_TEST_OPENROUTER_CATALOG=1 go test ./internal/ai -run TestOpenRouterLiveCatalog -count=1 -v
```

Live OpenRouter inference requires your own key and has not been verified by the automated suite.

## Integration tests

Use a disposable cluster and an explicitly selected kubeconfig. Build and install the chart using the [installation instructions](installation.md).

```sh
KUBECONFIG=/path/to/test-kubeconfig \
CB_TEST_TOKEN_FILE=/path/to/operator-token \
  bash tests/installation.sh
```

The script creates `tests/fixtures/workload.yaml` resources and checks inventory, topology, API authentication, and denied Kubernetes permissions. Run it with default chart settings, including logs disabled.

After enabling `features.logs=true`, open a port-forward on 18080 and run `CB_TEST_TOKEN_FILE=/path/to/operator-token python3 tests/logs_smoke.py`.

For browser tests, keep the port-forward open:

```sh
cd apps/web
CB_TEST_TOKEN_FILE=/path/to/operator-token npm run test:e2e -- dashboard.spec.ts
```

The runner uses Playwright's installed Chromium by default (`npx playwright install chromium`); set `CB_TEST_CHROME` to use another Chromium executable. `CB_TEST_URL` overrides the default `http://127.0.0.1:18080`.

For live inference, run a local backend with logs enabled, an approved Ollama endpoint, and an installed model. `tests/ai_smoke.py` defaults to backend port 18081 and model `gemma3:1b`. The browser equivalent is `CB_TEST_AI=1 npm run test:e2e -- assistant.spec.ts`; set the token file and backend URL as above. Both tests change provider configuration and should only target a test installation.

## Direct provider checks

OpenAI/DeepSeek tests exercise the official OpenAI Go SDK with controlled HTTP
responses, including streaming JSON, bounded output, endpoint isolation, explicit
keys, ambient OPENAI_* header rejection, no retries, safe HTTP/rate-limit errors,
unauthorized tool-call refusal, cancellation and incomplete streams. They also
exercise real registry investigations and saved-snapshot interpretation through
the same adapters. Configuration API tests verify authorization, paid consent,
key exclusion and credential removal. Catalog tests reject reflected keys and
respect explicit administrator allowlists.

Run `npm run test:e2e -- provider-settings.spec.ts` against the local Vite server
for the three browser fixtures: OpenRouter, OpenAI and DeepSeek. These verify
model selection, key entry/clearing, paid consent, provider switching and absence
of keys in browser storage. They mock backend responses; they do not send data
to external providers. A subsequent live DeepSeek `deepseek-flash` interpretation of the saved healthy
baseline completed on 2026-10-26 in about 5.8 seconds. Structured validation
passed; manual inspection found the Ready Deployment/Pod and the distinction
between an earlier scheduling warning and later successful scheduling supported
by the cited evidence. The input/source hashes matched the earlier failed
baseline attempt. The old failures retained no underlying reason, so this does
not establish their cause or resolution. The binary recorded modified build
provenance. Subsequent larger-budget results are described below. Repeated runs
and systematic semantic scoring remain unverified. Live GPT inference has not
been run.

## Tested environment

The 0.5.0 image was built locally and smoke-tested in three temporary containers:
AI disabled, OpenAI configured and DeepSeek configured. Each used a read-only
filesystem, dropped capabilities, a synthetic operator/provider key and an
unreachable Kubernetes endpoint. All served the UI and health endpoint,
reported version 0.5.0, denied unauthenticated API access, returned readiness 503,
kept the provider key out of configuration responses, and shut down with exit 0.
The direct-provider profiles selected their documented default model and fixed
origin without making an inference request. No existing cluster deployment was changed.
Snapshot output-budget checks subsequently verified explicit 4096-token requests
through controlled DeepSeek and Ollama SDKs, unchanged input fingerprints, early
rejection of invalid limits, extra context reservation and the unchanged 16 KiB
output bound. A subsequent live DeepSeek run completed three incident/recovery
snapshots at 4096 tokens and rejected the last recovery's inconsistent assessment.
The main observations aligned with recorded faults/recovery, while some extra
causal hypotheses were speculative. New tests validate both prompt examples and
ensure contradictory assessments still fail without leaking model text. The subsequent `snapshot-v2` / 4096-token retry completed for the final recovery.
Manual review confirmed its Ready Deployment/Pod observations and empty cause
list match the captured evidence. Each of the five phase snapshots now has an
accepted interpretation across retained attempts, with no unknown references in
the selected outputs. Mixed prompt versions and budgets, speculative earlier
causes, and limited repetitions prevent a systematic accuracy claim.
The full Go race suite, affected-package final race checks, `go vet`, frontend
build/format checks, the three provider browser fixtures and Helm lint passed.

The 0.4.0 production image was built and checked in a temporary container with an
unreachable Kubernetes endpoint: startup and UI serving worked, `/api/v1/status`
reported 0.4.0, unauthenticated API access was denied, readiness was 503, optional
data stayed unavailable/partial, AI was disabled and shutdown exited 0. Chart
lint passed. A subsequent read-only check observed the deployed 0.4.0 image with
1/1 ready replicas; it did not retest every UI or provider flow.

Inventory, Helm deployment lifecycle, RBAC, logs, and browser flows have been exercised on a single-node Kubernetes 1.34 kind cluster. Live inference was tested with Ollama 0.12.10 and `gemma3:1b` through a local backend; Pod inventory/log access was tested separately using the chart's ServiceAccount.

Related investigations are tested end-to-end through the HTTP/SSE boundary with a controlled provider and Kubernetes inventory, including consent, scope changes, identity checks, bounds and child evidence. Browser fixtures cover scope review, streaming and child-resource inspection.

Current metrics collection is covered with Kubernetes test clients, HTTP integration tests and browser fixtures. A live Metrics Server installation has not yet been verified.

NetworkPolicy enforcement, an in-cluster Ollama deployment, TLS gateways, other Kubernetes versions, and large-cluster performance have not been verified. Small-model answers can omit citations or misinterpret evidence; citation validation does not establish semantic correctness.

On 27 October 2026, the first fixed live DeepSeek snapshot batch recorded all
15 planned slots: seven accepted assessments and eight output-contract failures.
All six fault-phase responses were rejected. Coverage validation, report/review
template generation and a post-run ledger dry run passed; 51 accepted claims
remain unreviewed. This is distinct from the earlier mixed-configuration smoke
calls and from controlled SDK/process-kill tests. See the
[run record](evaluation/pilot-batch-2026-10-27.md).

Subsequent local contract checks cover nonempty cause examples, safe schema-path
and JSON-type diagnostics through controlled SDK output, and rejection of unsafe
imported diagnostic metadata. The full Go race suite and `go vet` passed. The new
reporter reproduced the v2 batch report exactly and preserved all 58 original
artifact hashes. `snapshot-v3` clarifies cause-level string uncertainty versus
the top-level array.

The subsequent [v3 live pilot](evaluation/pilot-v3-2026-10-27.md) accepted 15/15
responses with no retries, including 6/6 fault-phase responses. Plan coverage,
post-run ledger validation, cross-batch source/input matching and privacy checks
passed. All 58 v2 artifact hashes were preserved. The 117 v3 claims remain
unreviewed; these are completion/workflow checks, not semantic-accuracy tests.

The subsequent repeated-capture workflow passed controlled-client tests, the full
race suite and `go vet`. Clean-build live verification completed three new
workload lifecycles on Kubernetes 1.34.0: 15 verified captures, six injections,
constant runtime image, distinct identities and successful namespace cleanup.
All 15 bundles passed offline inspection/import; the new v3 plan passed dry-run
with no model calls. See the [record](evaluation/fresh-series-2026-10-27.md).

## Telegram and Teams notification checks (1 November 2026)

The full Go race suite, `go vet ./...`, backend build, frontend TypeScript/Vite
build, Helm lint and Secret-backed Helm rendering passed. Notification unit/API
checks cover consent, authentication, credential-presence responses, retaining
and clearing credentials, namespace/severity filtering, digest limits, repeat
suppression, shared test/automatic throttling, cancellation after sender entry,
independent channel failures, destination/IP restrictions, and Telegram/Teams
payload contracts. The final cancellation changes passed focused race/vet checks.

Ten mocked Chrome tests passed for notification configuration and tests, provider
settings and authentication. These checks do not establish real Telegram or
Teams delivery, tenant-policy compatibility, or live Kubernetes notification
behavior. No messages were sent to an external chat or channel and no new
container image was built/deployed for this feature.

## Benchmarks and optional integration

Run the local microbenchmarks for store snapshots, topology construction,
deterministic findings and related-scope resolution:

```sh
make bench
```

To compare the current checkout with a base ref using `benchstat`:

```sh
bash scripts/benchstat.sh main
```

The script installs `benchstat` when it is missing, creates a temporary
worktree for the base revision, runs the benchmarks on both revisions and
prints the comparison. Set `BENCH_COUNT` to change the repetition count.

The `integration` GitHub Actions workflow is manual (`workflow_dispatch`). It
creates a kind cluster, builds and loads the image, installs the Helm chart and
runs `tests/installation.sh`. It is intentionally not part of the default push
or pull-request workflow.
