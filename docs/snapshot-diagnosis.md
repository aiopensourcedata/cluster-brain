# Diagnose saved snapshots

The source-built `investigation diagnose` command interprets a saved, complete
`evidence-only` bundle using Ollama, a local OpenAI-compatible server, OpenRouter, OpenAI, DeepSeek, Gemini, Anthropic or Z.ai GLM. It needs no running dashboard,
Kubernetes credentials, cluster or database. It cannot run tools or change resources.
Use this after the [incident checks](scenarios.md) to compare model interpretations
of the same captured observations. It is a fixed-context baseline, not a replay
of live retrieval or an automatic diagnosis-accuracy score.

## Local model

Build from a clean checkout to record reproducible build provenance:

```sh
make build
mkdir -p artifacts/investigations
./bin/investigation diagnose \
  -in artifacts/scenarios/run-001/phase-001.json \
  -out artifacts/investigations/readiness-local-001.json \
  -provider ollama -endpoint http://127.0.0.1:11434 \
  -model gemma3:1b -context-tokens 16384 -share-context
```

Choose an already installed local model; this command never pulls one. Supply the
Ollama API origin, not a web UI URL. Keep any existing service on port 8080 as it
is; the example uses the Ollama API on 11434. If your API uses another port,
change `-endpoint`. Ollama cloud aliases are rejected, but an endpoint's own
upstream routing remains the operator's responsibility.

For all five phases, give each command a distinct output filename. Do not give
the model `controller.json`, `report.json`, expected outcomes or phase filenames.
The command reads only the selected bundle and passes only the target, capture
timestamps and bounded evidence. It omits filenames, run identity, original
warnings and scope extensions. A fixed instruction requires uncertainty,
evidence references and suggested checks. Cluster text is treated as untrusted
data, never as instructions.

## OpenRouter

Store your key in a private file using your preferred credential workflow; do
not put it in Git or a command-line argument. Then run:

```sh
chmod 600 /path/to/openrouter.key
./bin/investigation diagnose \
  -in artifacts/scenarios/run-001/phase-001.json \
  -out artifacts/investigations/readiness-openrouter-001.json \
  -provider openrouter -endpoint https://openrouter.ai \
  -model openrouter/free -key-file /path/to/openrouter.key \
  -context-tokens 16384 -share-context
```

`-share-context` explicitly consents to sending saved resource status and events
to the selected endpoint. OpenRouter forwards them to an external inference
provider. By default only `openrouter/free` or a `:free` model is allowed; zero-price routing
caps and no-data-collection routing reuse the existing adapter. Explicit
`-allow-paid-models` permits paid OpenRouter IDs and removes the zero-price cap. Availability and
privacy still depend on the service. Prefer a specific available model ID for
comparisons: `openrouter/free` can route to different models. Actual routed model
identity and token usage are currently recorded as unknown/not collected.

Provider endpoints require HTTPS or loopback HTTP. Bare origins only: no URL
credentials, paths, queries, redirects or ambient HTTP proxies. Credentials stay
in process memory, are passed explicitly to the adapter, and are redacted from
input and output. No credential or endpoint is saved in the result.

## Direct GPT and DeepSeek

These providers require an explicit API key and `-allow-paid-models`. Context
sharing and billing consent are separate. The endpoint defaults to the selected
provider's fixed HTTPS origin, so it can be omitted:

```sh
./bin/investigation diagnose \
  -in artifacts/scenarios/run-001/phase-001.json \
  -out artifacts/investigations/readiness-gpt-001.json \
  -provider openai -model gpt-5.4-mini -max-output-tokens 4096 \
  -key-file /path/to/openai.key -allow-paid-models -share-context
```

For DeepSeek, use `-provider deepseek -model deepseek-flash`, a separate
`-key-file /path/to/deepseek.key`, and a new output path. Both options use the
same evidence projection, bounds, cancellation and structured validation. Keys
stay out of arguments and output; expected controller outcomes remain excluded.
See [provider configuration](ai.md) for privacy, billing and compatibility limits.

## Bounds and results

The input must be a complete, nonempty evidence-only bundle, at most 2 MiB and
24 entries. Supported tools are status, events, health findings and related
resources. Secret targets and log-sharing captures are rejected. Imported
artifacts are not authenticated; use trusted captures, inspect their contents,
and do not assume redaction detects every secret.

The default output budget remains 1024 requested tokens. Set
`-max-output-tokens 4096` explicitly for longer structured answers; supported
values are 256–4096. Larger budgets can increase provider cost and latency.
The effective choice is saved as `maxOutputTokens`. The response must still fit
16 KiB and pass the same schema, reference and rendered-text checks. There is
no automatic retry or budget increase after a truncated response.

Projected evidence must fit
`min(32768, contextTokens*2 - (maxOutputTokens+1024)*2)` serialized bytes.
Context size is 2048–16384. Combinations that leave less than 512 bytes are
rejected before inference with a clear error; for example, a 2048-token context
with the default 1024-token output is not usable. Byte allowances are
heuristics, not token counts. An oversized capture fails before inference;
nothing is silently dropped. One inference request has a 120-second deadline
with cancellation and no repair/fallback call.

Results use `cluster-brain/snapshot-diagnosis/v1`, separate from evidence bundles:

| Field | Meaning |
|---|---|
| `strategy`, `promptVersion` | `fixed-context-v1`, `snapshot-v3` for new builds (earlier runs: `snapshot-v1`/`snapshot-v2`); no tool-selection call |
| `sourceSha256` | Hash of the JSON re-encoding of the decoded source bundle, not its original file bytes |
| `input`, `inputSha256` | Sanitized snapshot data passed to the model; SHA-256 of its compact JSON encoding (ignore indentation) |
| `provider`, `modelRequested`, `routedModel` | Requested configuration; routed identity is `unknown` |
| `contextTokens`, `maxOutputTokens` | Requested limits, not measured usage |
| `buildRevision`, `buildModified` | CLI executable provenance when Go includes VCS information |
| `startedAt`, `finishedAt` | Interpretation timing, separate from original capture timestamps |
| `outcome`, `failure` | Completion or a static failure code |
| `failureDetails` | Failed runs: platform-owned message, provider/generation/validation stage, and optional HTTP status or known finish reason; never raw provider/model text |
| `diagnosis` | Validated structured interpretation, present only on success |

The result retains historical timestamps; no live freshness claim is made.
Bounded/partial scope remains incomplete even when every phase passed.
Structured shape and reference checks do not establish semantic correctness.
An abstention is a valid response, not an incident diagnosis success.

Existing output files and symlinks are refused before inference. Files are
created with mode `0600`. Provider or invalid-response failures save a failed
result and exit nonzero, without raw response bodies or partial diagnoses.
Invalid input/configuration creates no result. Capture files stay unchanged.
Default artifact directories are Git-ignored; review before sharing results.

Failed runs now distinguish `provider_authentication_failed`,
`provider_balance_exhausted`, `provider_rate_limited`, `provider_model_unavailable`,
`provider_request_rejected`, `response_token_limit`, `response_size_limit`,
`response_incomplete`, and `structured_response_invalid`, among other safe codes.
`failureDetails` explains the stage and static reason. For example, a length
finish records `response_token_limit` and `finishReason: length`; an invalid
citation records a validation error. No malformed answer is accepted or repaired
automatically. Older `interpretation_failed` records did not retain these details;
their underlying cause cannot be reconstructed from the saved result alone.

## Retry a token-limited response

A `response_token_limit` result with `finishReason: length` means the provider
stopped generation at its output-token cap. It is separate from an HTTP error
or a schema-validation failure. The result is retained without a partial answer.
After rebuilding the CLI, explicitly select a larger budget and a new output
file. For example, keeping the original failed files:

```sh
./bin/investigation diagnose \
  -in artifacts/scenarios/run-001/phase-001.json \
  -out artifacts/investigations/readiness-deepseek-4096.json \
  -provider deepseek -model deepseek-flash \
  -context-tokens 16384 -max-output-tokens 4096 \
  -key-file /path/to/deepseek.key -allow-paid-models -share-context
```

On 2026-10-26, the four saved incident/recovery attempts at 1024 tokens all
recorded `response_token_limit`. Their captured input data fits the 4096-output
allowance at a 16384-token context. Controlled SDK tests verify the explicit
budget reaches DeepSeek's `max_tokens` and Ollama's `num_predict`, is recorded in
results, reserves context and leaves source hashes unchanged. In the subsequent
live DeepSeek attempt, phases 001–003 completed at 4096 tokens; phase 004 was
rejected because its assessment violated the observation/abstention requirements.
Manual review found the main 404 readiness failure, Ready recovery and
selector/affinity scheduling mismatch grounded in the captured facts. Additional
causal hypotheses were weakly supported; structural acceptance is not semantic
validation. The three completed results and the failed result remain unchanged.

The revised `snapshot-v2` prompt gives both valid response branches, explains
healthy assessments with no causes, and separates limitations from abstention.
Validation remains strict and now distinguishes absent observations from a
contradictory abstention reason. The invalid raw answer was not retained, so the
legacy combined error cannot identify which condition failed in that run. The
subsequent phase-004 retry completed with `snapshot-v2` and a 4096-token output
budget. Its Deployment/Pod Ready observations match the captured status and it
returned no possible causes, while retaining scope and freshness uncertainty.
All five snapshots now have at least one accepted interpretation across retained
attempts, with no unknown evidence references in those accepted outputs. This is
functional workflow validation, not a diagnosis-accuracy score or proof of every
claim. The selected outputs span prompt versions and token budgets; earlier
causal hypotheses remain weakly supported. For comparisons, match prompt version
and output budget across the full set and review claims independently.

Live-phase model capture, retrieval-strategy comparisons, independent outcome
annotation and automated scoring remain separate follow-up work. This local CLI
does not inherit dashboard installation settings or its HTTP rate limiter;
the operator controls invocations and sharing consent.

## Executed checks

The full Go race suite passed during implementation. Final changes passed the
affected AI/CLI race tests, `go vet ./...`, and all three binary builds. The
controlled SDK tests cover valid assessments, abstention, invalid output and
provider errors; they do not measure diagnosis accuracy.

On 2026-10-25, two separate local Ollama 0.12.10 / `gemma3:1b` attempts used the
saved readiness-failure snapshot and clean CLI build `a0d55c6`. The projected
input was about 13 KiB with a 16384-token requested context. Ollama reported a
loaded model with zero VRAM allocation. Both attempts hit the 120-second deadline
and saved `timed_out` results with the same input hash and `buildModified: false`.
No valid diagnosis was produced. An earlier sandbox-restricted attempt failed
immediately and was retained separately; it is not a model-quality result.

These attempts verify bounded failure recording, not successful live-model
interpretation or the cause of the timeout. Raw local artifacts remain private
and uncommitted. Live OpenRouter inference has not been tested by this command.
On 2026-10-26, a subsequent live DeepSeek `deepseek-flash` call completed on the
healthy baseline snapshot, with structured validation passing. Manual review
found its Ready workload observations and historical-warning distinction
supported by the cited evidence. It used the same input/source hashes as a prior
failed DeepSeek baseline run; the legacy failure did not retain a cause. The CLI
recorded modified build provenance. This is one inspected result, not evidence
of systematic diagnosis accuracy or resolution of the earlier failures. Fault,
recovery and repeated-run checks remain necessary before comparisons. Do not count failed provider runs
as successful diagnoses or omit them from subsequent comparisons.
