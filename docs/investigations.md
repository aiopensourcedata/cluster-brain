# Investigation evidence capture

The optional `investigation` CLI captures an explicitly requested investigation
from the authenticated Cluster Brain API and inspects it offline. It uses the
existing read-only tools and consent checks. No database, automatic upload, or
additional Kubernetes permissions are needed. Offline inspection needs no model.

Build both binaries with `make build`, or build the CLI alone:

```sh
go build -o bin/investigation ./cmd/investigation
```

The API must also be built from this checkout and restarted. Earlier images,
including the original 0.3.1 image, do not emit the required run metadata. This
change does not publish a new container image or replace your running deployment.

## Capture a run

Use a development or disposable installation, configure AI using the existing
Settings page or API, and keep its endpoint private. Capture invokes a real
investigation and shares context with the configured provider. Provider costs,
quotas, and the normal investigation rate/concurrency limits apply.

Create a request file using a resource that actually exists:

```sh
mkdir -p artifacts/investigations
cat > artifacts/investigations/request.json <<'JSON'
{
  "question": "Why is this Pod pending?",
  "target": {"kind": "Pod", "namespace": "YOUR_NAMESPACE", "name": "YOUR_POD"},
  "shareContext": true,
  "includeRelated": false,
  "includeLogs": false
}
JSON

./bin/investigation capture \
  -url http://127.0.0.1:8081 \
  -token-file /path/to/operator-token \
  -request artifacts/investigations/request.json \
  -out artifacts/investigations/run-001.json

./bin/investigation inspect -in artifacts/investigations/run-001.json

# Reassess age at an explicit time; omit -at to use run completion time.
./bin/investigation inspect -in artifacts/investigations/run-001.json \
  -max-age 2m -at 2026-10-25T18:00:00Z

# Assess at the current clock time; the chosen time is included in output.
./bin/investigation inspect -in artifacts/investigations/run-001.json -at now
```

Credentials come from a file, not command arguments or stored bundle settings.
HTTP is accepted only for loopback origins; use HTTPS for remote connections.
Redirects are rejected. Output is a new file with permissions `0600`; existing
paths, including symlinks, are never overwritten. Choose another filename for
the next run. SIGINT cancels the HTTP request.

For related resources, first review `/api/v1/ai/scope` using the UI or authenticated
API. Set `includeRelated: true` and supply that preview's `version` as
`scopeVersion`. The CLI does not silently preview or approve scope expansion.
Logs require both installation enablement and separate `includeLogs: true`.

A terminal provider error after run metadata saves a `failed` bundle and returns
exit code 1. The bundle preserves partial evidence and any emitted answer text.
Authentication errors, incomplete connections, invalid streams, and errors before
metadata leave no output file. These transport failures need to be recorded by
the future scenario runner rather than counted as successful investigations.

## Bundle contract

Schema: `cluster-brain/evidence/v1` (both envelope and run metadata).

| Field | Meaning |
|---|---|
| `run` | Random run ID, server start time, target, configured provider/model, context setting, sharing flags, approved scope fingerprint and retrieval strategy |
| `finishedAt` | Server terminal-event time; independent of the capture machine's clock |
| `outcome`, `failure` | Complete or failed stream and sanitized terminal failure message |
| `scope` | Public reviewed scope, when related resources were requested |
| `evidence` | Bounded tool results with IDs, target UID/resource version when available, collection time, source, optional upstream `observation`, and notices |
| `answer`, `warnings` | Sanitized text actually emitted and platform warnings |
| `retrieval` | Optional strategy, effective limits, attempted/omitted tool records, serialized evidence sizes and collection timings |
| `diagnosis` | Optional validated structured interpretation; available with `responseFormat: structured-v1` |

The source labels distinguish informer inventory, reviewed scope, Pod logs,
metrics cache, and unavailable history. UID and resource version identify the
target read, not every nested event, log line, or metrics sample. Collection time
is the tool execution time, not proof of recent source synchronization. Watch
notices and metrics sample timestamps still matter. A bundle is not atomic.

The CLI bounds stream/bundle input to 2 MiB, individual stream lines to 256 KiB,
evidence to 24 entries, and answer text to 16 KiB. Unsupported schema versions,
duplicate evidence IDs, missing terminal metadata, and invalid records fail closed.

Offline inspection returns citation occurrences, unknown citation IDs, uncited
evidence, missing target identity/source, unavailable/truncated tool results,
future collection times, and maximum collection age at the run's end. Collection
age is deterministic; it is **not** a source-freshness classification. No semantic
support score, diagnostic accuracy, token usage, or recovery improvement is inferred.

## Freshness and identity assessment

The inspection's `assessment` object adds per-entry checks and cross-entry
conflicts. This is an offline operation: it neither reads the cluster nor invokes
a provider. Existing v1 bundles remain readable; missing observation metadata
stays unknown. No timestamp is invented from object status, resource version,
file modification time, or collection time.

| Field | Meaning |
|---|---|
| `at`, `maxAgeSeconds` | Assessment clock and age threshold; defaults to run completion and 120 seconds |
| `collectionState` | `recent`, `stale`, or `invalid`, based on tool collection time |
| `observationState` | `recent`, `stale`, `unknown`, or `invalid`, based only on recorded upstream timing |
| `windowStart`, `windowEnd` | Available sample interval, derived from upstream timestamp and window |
| `availability` | Explicit tool availability when reported; otherwise `unknown` |
| `revalidationRequired`, `reasons` | Entries requiring review/fresh authorized evidence before combining or reusing them |
| `conflicts` | Paired evidence IDs for target recreation, opaque version changes, or inconsistent status summaries for the same UID/version |

A collection or observation age greater than `-max-age` is stale; equality is
recent. This threshold is configurable, not a source health guarantee. A newly
read informer object still has unknown source freshness unless an upstream
observation timestamp is recorded. Missing source timing alone does not trigger
endless revalidation of informer data.

`observation` currently comes from Metrics API samples and contains `observedAt`,
`windowSeconds`, and `basis: metrics-sample`. Sample time is distinct from tool
execution time. Future sample times, negative/overflowing windows, and malformed
timing remain invalid rather than being silently corrected. A collection after
run completion remains invalid even when inspecting at a later time. Inspecting
before completion or with a nonpositive age threshold returns an error.

Different UIDs for the same target name indicate replacement. Unequal versions
for the same UID indicate change, with no numeric ordering or implied failure.
Different resource-status summaries for the same UID/version flag a conflict.
Checks never compare different names/namespaces/kinds or declare a winner based
on array order. Real changes can be harmless; review before combining them.

Live single-resource tools now pin the initial UID on every invocation, as related
scope tools already do. If it changes, that tool returns unavailable evidence
instead of sharing the replacement's cached content. Authorization, log consent,
and cancellation still apply. Cached UID checks are not atomic with upstream
Pod log requests. Automatic refresh, retry, and model-answer revision are not
implemented by offline inspection.

## Privacy and current limits

Bundles omit request questions, chat history, provider endpoints, and credentials.
Answers may repeat question content. Evidence and answers still contain operational
context and may contain sensitive text missed by best-effort redaction. Review
and sanitize exports before sharing. The default artifact directory is ignored by
Git; controlled fixtures must live separately from real captures.

These records support offline inspection, not exact inference replay: resolved
router model identity, weights/build digests, full prompts, token accounting,
and hidden fault expectations are not recorded yet.
No server-side capture history or UI download is introduced. See the
[roadmap](architecture/investigation-roadmap.md) for the next stages.

See [budgeted retrieval](retrieval.md) for opt-in priority ordering, request limits,
bounded version rechecks, and collection records. Inspection preserves this
report when present. The byte counts are not provider token usage.

To capture structured interpretations, add `responseFormat: structured-v1` to
the request. Offline inspection summarizes disposition and claim/check counts.
Complete imports verify the diagnosis and its text projection against recorded
evidence. See [structured answers](structured-answers.md) for the contract and
validation limits.

The [scenario runner](scenarios.md) produces evidence-only bundles with
`run.mode: evidence-only`. They contain no model output, provider/model settings,
or diagnosis. Inspection exposes `runMode` to distinguish them from AI
investigations. Newly captured AI runs use `run.mode: investigation`; legacy
bundles can omit the field. An evidence-only completion records successful
collection, not an AI diagnosis or successful incident investigation.

Use [snapshot diagnosis](snapshot-diagnosis.md) to interpret these saved observations
with a local or cloud model. It saves a separate result; it does not modify the
evidence-only source or retrieve fresh cluster data.

### Google Gemini

Select **Google Gemini** in Settings, enter a Google AI Studio API key, select a
text model (default `gemini-3.8-flash`), enable potential provider charges, and save.
Model discovery uses the saved credential. Keys remain on the server; each
investigation still requires evidence-sharing consent. Google account quotas and
billing apply, including any account-specific free tier. Explicit installation
allowlists must include `https://generativelanguage.googleapis.com`.

The adapter uses the existing Go SDK through Google's documented
[OpenAI compatibility API](https://ai.google.dev/gemini-api/docs/openai), with a
fixed origin and `/v1beta/openai` prefix. It does not enable provider tools.

### Anthropic Claude

Select **Anthropic (Claude)** in Settings, enter an Anthropic API key, allow paid
inference, enable AI, and save. The default is `claude-haiku-5-5`; load the saved
connection's models to choose another text model available to your account.
Explicit installation allowlists must include `https://api.anthropic.com`.

The adapter uses the official Apache-2.0-licensed
[Anthropic Go SDK](https://github.com/anthropics/anthropic-sdk-go), pinned in
`go.mod`, with its native Messages streaming API. It sends no provider tool
configuration and rejects tool-use responses. Keys stay server-side; errors do
not return upstream response bodies. Structured answers use the same schema and
citation validation as other providers. Input token accounting includes reported
cache-read/cache-creation tokens; cost is unavailable unless separately estimated
from recorded usage and dated rates. Settings remain process-local unless supplied
through the Helm/environment configuration. These integrations are covered by
mocked SDK/browser tests; live provider availability requires your own key.
