# Reliable investigation roadmap

This roadmap strengthens investigation reliability and repeatable testing. The
dashboard remains useful without AI. Validation runs are opt-in, read-only on
the investigation side, and must not change production clusters.

## 1. Versioned evidence capture (implemented)

Add resource identity and collection-source provenance to tool evidence. Emit
non-secret run metadata through the existing authenticated investigation stream.
Provide a CLI that explicitly captures a run into a private, versioned JSON file
and inspects it offline without a model, cluster, or database.

Acceptance: capture successful and failed streamed investigations; preserve
truncation and unavailable evidence; reject incomplete streams and unsupported
schemas; never overwrite output files; test credential exclusion and bounds.
Inspection measures citation references and collection age, not semantic truth or
continuous cache freshness. A capture is not a full inference replay yet.

Implemented by `internal/evidence` and `cmd/investigation`; usage and schema are
documented in [evidence capture](../investigations.md). Verified with the full Go
race suite, `go vet`, and builds for both API and CLI. Integration coverage uses
the authenticated API, real registry, and a controlled provider endpoint. The initial live incident pilot is recorded below.

## 2. Freshness and identity assessment (offline checks implemented)

Model collection time separately from source observation time and sample windows.
Assess missing provenance, recreated UIDs, changed resource versions, unavailable
sources, and contradictory observations. Resource versions are opaque identifiers,
not timestamps or a cross-resource clock. Informer reads are not atomic snapshots.

Acceptance: deterministic stale/missing/conflicting evidence tests, explicit
unknown states, and revalidation through authorized tools before using changed
identities. Start with offline assessment before altering live diagnosis behavior.

The CLI now assesses collection age separately from upstream observation age,
retains unknown states for informer freshness, and reports invalid timing,
unavailable/truncated results, changed UIDs/versions, and conflicting status
summaries. Metrics evidence includes the upstream sample time/window when a
sample exists. Default checks use run completion time; explicit time/age flags
allow repeatable checks of older captures.

Single-target tools now check the original UID before every invocation, matching
the related-scope identity guard. Replacement objects yield unavailable evidence;
they are not automatically approved. These cache checks are not atomic with
upstream log requests. Offline conflict findings do not automatically refresh
evidence, choose a winning version, or change the model answer. Bounded cache
version rechecks are implemented by stage 3; synchronous API refresh is deferred.

## 3. Budgeted evidence retrieval (implemented)

Keep current retrieval as a named baseline. Add a deterministic strategy that
prioritizes relevant status, warnings, and counter-evidence within approved scope.
Record tool attempts, omissions, bytes, timing, and stopping reasons. Never expand
scope silently; ask for new approval when the relevant dependency is outside it.

Acceptance: reproducible strategy comparisons using the same scope and budgets;
tests for deterministic ordering, exhaustion, cancellation, and denied access.
Token estimates must be distinguished from measured provider token usage.

The default `status-first-v1` retains existing ordering; opt-in `priority-v1`
checks root/affected resources, a healthy comparison peer when available, and
warnings before larger optional output. Both enforce exact serialized evidence
byte limits and the same maximum registry calls. Priority schedules at most one
UID-pinned cache status recheck per resource when tool versions differ; it cannot
expand approved scope or refresh unavailable upstream sources.

SSE/capture/inspection now preserve structured collection records with attempts,
omissions, timings, byte counters and stopping reasons. Bounds and counters are
validated on import. See [retrieval](../retrieval.md). No strategy quality or
performance advantage is established by controlled integration checks alone.

## 4. Structured diagnostic claims (implemented)

Introduce a versioned output contract for observations, possible causes, supporting
and conflicting evidence, uncertainty, and recommended next checks. Keep plain
streaming responses available until the structured path is reliable.

Acceptance: validate reference existence and structure; reject malformed output;
support abstention. Semantic support must be checked against independent annotations;
it is not inferred merely from citation validity or a model's confidence statement.

The optional `structured-v1` response includes typed observations, possible causes,
support/conflict references, uncertainty, next checks, and abstention. Invalid
JSON, unknown references/fields, duplicate keys, and unavailable cause references
are rejected before model output is displayed. Plain streaming remains default.
The dashboard exposes a format option; capture/import preserve and validate the
structured object. See [structured answers](../structured-answers.md). Live DeepSeek snapshot responses now cover all five pilot phases across retained
attempts; some earlier causal hypotheses were weakly supported. Prompt versions
and output budgets differed. This verifies the workflow for those calls, not
systematic semantic correctness, model reliability or strategy superiority.

## 5. Reproducible incident harness (initial live pilot verified)

Evaluate reuse of AIOpsLab/ITBench before building deployment and fault plumbing.
Start with one disposable application and a few controlled failure scenarios;
add a second application and independent repetitions after the pilot works.

Keep fault-injection credentials and hidden expected outcomes outside the investigator.
Require explicit kubeconfig/context and isolated namespaces. Include healthy
controls, recovered incidents, missing observations, scope limits, and failed
provider calls. Verify injection and cleanup; do not touch existing workloads.

Acceptance: a documented command produces incident records, evidence bundles,
verified expected outcomes, and machine-readable outcomes from a disposable environment.
Fixture tests must be labeled separately from live scenario results.

The standalone Go pilot runs baseline, readiness failure, recovery, scheduling
failure and recovery checks, with UID-guarded cleanup and a separate read-only
observer. It exports evidence-only bundles and private controller outcomes; no
model is called. See [usage and limits](../scenarios.md),
[tooling decision](scenario-tooling.md), and [security](../security/scenarios.md).
Controlled client tests, a fixture-container smoke, and a live Kubernetes 1.34
kind run passed. The live run verified all five phases, passed the observer access
review gate, and deleted its namespace. Scope bounds and modified-build provenance
limit the result; see the scenario documentation. Additional applications, live model
capture, missing-data cases and external adapters remain work.

The source-built `investigation diagnose` command now provides a fixed-context
interpretation of saved evidence-only bundles with Ollama, OpenRouter, OpenAI or DeepSeek.
It excludes controller plans, outcomes and filenames from model input, retains
capture timestamps, requires sharing consent, and saves validated structured
answers or explicit failures separately. It has no Kubernetes client. See
[snapshot diagnosis](../snapshot-diagnosis.md). This does not replace live-phase
capture, retrieval comparisons or independent semantic annotation.

Two clean-build local Ollama snapshot attempts reached the inference deadline;
failures were preserved. Subsequent live DeepSeek attempts produced accepted
responses for each of the five phase snapshots after output-budget and prompt
adjustments. They are a functional smoke check across retries, not a consistent
comparison batch. See the snapshot guide for executed checks and limits.

The offline `investigation report` command now consolidates existing artifacts,
preserves failures and groups results by source/build/model/prompt/output budget.
It verifies input hashes and response contracts, deduplicates copies and flags
conflicting records. Claim-review templates now preserve model qualifications,
citations and interpretation identities, start unreviewed and summarize
human-provided judgments separately. No semantic accuracy is inferred from
completion or unedited templates. See [offline evaluation](../evaluation.md).
Fixed [case manifests and run plans](../experiments.md) now pin the verified pilot
snapshots, configuration, prompt, exact executable and planned repetition slots.
Single-slot diagnosis binds results to a plan; reports flag missing, repeated
and incompatible slots without relabeling historical attempts. Expectations stay
outside model context. A [resumable sequential runner](../batch-runner.md) now
records durable intents and retains results, skips failed/uncertain slots and
recovers validated results saved before an interrupted finish record. Independent
annotations and broader case-level ground truth remain needed.

The [first fixed live batch](../evaluation/pilot-batch-2026-10-27.md) recorded all
15 slots: seven accepted assessments and eight structural validation failures,
including all six fault-phase responses. None of its 51 accepted claims have
independent review. Investigate output-contract reliability before additional
comparative runs; preserve this batch unchanged. Then add independent incident
repetitions, live-phase retrieval capture, broader faults/applications and the
comparisons below. No additional paid inference is needed to inspect the saved
results or develop local contract tests.

Local [contract hardening](../structured-output.md) now distinguishes the
uncertainty field types, adds a tested cause-bearing example, versions new
snapshot prompts as v3 and records allowlisted shape diagnostics. Existing v2
reports remain unchanged. The [separate v3 batch](../evaluation/pilot-v3-2026-10-27.md)
then accepted all 15 responses, including six fault-phase responses. This is a
development-set completion result; its 117 claims remain unreviewed. Selected
temporal/causal statements need scrutiny. The old rejected bodies do not establish
their precise format error, and general diagnostic reliability remains unproven.

Three [fresh workload lifecycles](../evaluation/fresh-series-2026-10-27.md) then
verified 15 new phase captures and six injections using clean controller builds.
Distinct namespace identities and cleanup were checked, while all runs still
share one fixture/cluster and two fault types. The separate 15-case, one-response
v3 plan has only passed dry-run; no model or human-review result is inferred.

## 6. Comparisons, validation, and open artifacts

Add adapters for rules-only, fixed-context, existing retrieval, and the proposed
retrieval strategy. Evaluate a comparable external investigator before claiming
an advantage. Pin model/build/configuration identifiers; record provider failures
and routed-model uncertainty. Archive sanitized inputs, annotations, complete
outcomes, and scripts for regenerating comparisons.

Acceptance: report diagnosis accuracy and coverage, unsupported claims, latency,
bytes/tokens/tool calls, and policy violations separately. Compare the same
incidents and distinguish repeated model responses from separate incidents.
No resilience/recovery improvement claim without measuring that outcome.

## Open-source boundaries

- Keep dependencies and artifact licenses documented; no proprietary service is required.
- Local models and offline inspection remain supported.
- Evidence files may contain sensitive operational context despite best-effort
  redaction. No automatic uploads or persistent capture in the server.
- Never archive API keys, auth headers, unrestricted logs, or raw Secrets.
- Use small documented schemas, ordinary files, and current module boundaries;
  introduce infrastructure only when validation demonstrates a need.
- Broad UI expansion, additional providers, and write actions are outside this roadmap.

Track completion with code and executed checks. Mark unverified cluster/model
combinations and remaining limitations explicitly.
