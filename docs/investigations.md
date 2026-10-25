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
change does not publish a new container image or upgrade your installation.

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
| `run` | Random run ID, server start time, target, configured provider/model, context setting, sharing flags and approved scope fingerprint |
| `finishedAt` | Server terminal-event time; independent of the capture machine's clock |
| `outcome`, `failure` | Complete or failed stream and sanitized terminal failure message |
| `scope` | Public reviewed scope, when related resources were requested |
| `evidence` | Bounded tool results with IDs, target UID/resource version when available, collection time, source and notices |
| `answer`, `warnings` | Sanitized text actually emitted and platform warnings |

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

## Privacy and current limits

Bundles omit request questions, chat history, provider endpoints, and credentials.
Answers may repeat question content. Evidence and answers still contain operational
context and may contain sensitive text missed by best-effort redaction. Review
and sanitize exports before sharing. The default artifact directory is ignored by
Git; controlled fixtures must live separately from real captures.

These records support offline inspection, not exact inference replay: resolved
router model identity, weights/build digests, full prompts, token accounting,
per-tool attempts/timing, and hidden fault expectations are not recorded yet.
No server-side capture history or UI download is introduced. See the
[roadmap](architecture/investigation-roadmap.md) for the next stages.
