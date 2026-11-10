# Supported scope and remaining work

The dashboard supports inventory, deterministic health findings, topology, optional Ollama/local OpenAI-compatible/OpenRouter/OpenAI/DeepSeek investigations, and bounded Pod logs. Current constraints:

- Health findings cover selected container, Pod, Node, Deployment, Job and Service states. They are cached observations, not root-cause diagnoses or a complete health check. Endpoint absence requires initial Service/EndpointSlice sync. The overview shows at most 20; the findings API supports pagination. Watch errors can make findings stale.

- Providers are Ollama, local OpenAI-compatible, OpenRouter, OpenAI, DeepSeek, Google Gemini, Anthropic Claude and Z.ai GLM; external K8sGPT/HolmesGPT adapters are not implemented. OpenRouter free-model quotas, routing and privacy restrictions can make inference unavailable. Its SDK is beta and pinned. Investigations default to one target, with optional reviewed expansion to at most eight resources / three confirmed hops in the same namespace. The model selects bounded tools, not targets or API paths. Large scopes can omit/truncate evidence within context and 24-entry limits; stale inventories can miss relationships. Citation validation checks IDs, not the semantic truth of a claim. Redaction is best effort. The configured inference server may route data elsewhere.
- Provider configuration is in memory (environment/Secret defaults for restarts). Conversations stay in browser memory with at most six bounded prior messages sent per request; no durable conversations, shared sessions or investigation audit store yet.
- The optional capture CLI exports private evidence bundles. Offline inspection flags old/unknown observations and UID/version/status conflicts; it does not refresh evidence or establish semantic correctness. Source observation times are currently available for metrics samples only. Per-tool UID checks use cached inventory and are not atomic with upstream Pod log requests. Exact inference replay and UI exports are not available yet.
- Retrieval defaults to status-first ordering; priority ordering is opt-in through the API/capture request. It uses cached summaries and one bounded status recheck on version drift, not causal inference or synchronous API refresh. Exact evidence JSON bytes and registry-call limits are enforced; token usage and diagnostic quality improvements are not measured. The dashboard has no retrieval strategy selector yet.
- Structured answers are opt-in and validated for schema/reference integrity, not semantic truth. Models can fail the format; rejected output is not shown or silently retried. Scope hints and next checks are suggestions with no execution or approval authority. Live DeepSeek snapshot responses have passed validation across all five pilot phases over retained attempts, with mixed prompt versions/output budgets; other model combinations and systematic semantic quality remain unverified.
- The disposable scenario runner is an initial one-application/two-fault smoke harness with evidence-only snapshots. It requires a dedicated loopback kind context and separate controller credentials. Client and fixture-container tests passed, followed by a live Kubernetes 1.34 kind run verifying all five phases, observer access-review gates and namespace cleanup. Four captures had bounded scope truncation and the runner recorded a modified build; clean pinned repetitions remain necessary for comparisons. Multi-service adapters, live model investigations, missing-data scenarios and comparative scoring are remaining work.
- Pod logs require an opt-in feature flag and `get pods/log`. Viewer: 100 lines; API: up to 500 lines; both max 32 KiB / last hour. AI uses the first regular container, only with separate consent. No following, log persistence or aggregate multi-Pod log retrieval.
- Current CPU/memory samples require `features.metrics=true` and a compatible `metrics.k8s.io/v1beta1` API. Metrics are sampled every 30 seconds; samples older than two minutes are stale. No historical metrics, Prometheus, throttling, network, disk or cost integration. The collector caps each kind at 5000 samples and reports truncation.
- The dashboard has no history database, change feed, rollout timeline or incident store. Current deployment revision is metadata, not historical storage. Scenario artifacts are separate developer output.
- No arbitrary resource types/CRDs, YAML/spec editor or writes. Sanitized summaries intentionally exclude potentially secret-bearing specifications.
- Installation-scoped shared operator/administrator token only; no OIDC, per-namespace browser authorization or individual audit identities. Namespace filters are navigation. AI has per-installation rate/concurrency limits, but general inventory/log APIs do not yet have per-client rate limits or a multitenant service guarantee.
- Browser inventory refresh uses REST every ten seconds; backend uses Kubernetes list/watch informers. AI answers stream over SSE. SSE inventory updates are deferred.
- Initial sync status does not establish current API reachability. Watch-error timestamps remain visible after reconnect. No watch-age SLO or resource-specific degraded readiness yet.
- Graph capped at 500 nodes / 2000 edges; namespace selector capped to first 200 namespaces in UI, while API pagination can retrieve the remainder. Graph type filtering hides other kinds and their edges. No service traffic/traces. Missing referenced objects are not fetched to prove existence.
- Snapshots are copied from the in-memory cache per request. This is suitable for an initial small cluster; large-cluster memory/performance and admission/API disablement behavior need measurement.
- Images are built locally; no published registry image, signed release, SBOM, Helm repository or supported release compatibility policy yet.

See [testing](testing.md) for coverage and tested environments.

Saved evidence-only snapshots can be interpreted with the source-built CLI. This
fixed-context path has no fresh retrieval, tool selection, measured token usage,
known routed-model identity, or automatic semantic scoring. It does not inherit
the dashboard's AI-disabled flag or provider configuration: local invocation and
explicit sharing consent are separate operator decisions.

The first fixed 15-slot DeepSeek batch subsequently recorded seven accepted
assessments and eight structural validation failures. All six fault-phase
responses were rejected, so it has not demonstrated usable fault diagnosis for
that configuration. No retries were substituted. All 51 accepted claims remain
unreviewed. See the [27 October run record](evaluation/pilot-batch-2026-10-27.md).

A separate v3 batch subsequently accepted all 15 responses on the same snapshots,
including all six fault-phase answers. That establishes structural completion
for those calls, not correct diagnosis: all 117 claims remain unreviewed, with
selected temporal and causal claims needing scrutiny. It is a small development
set with no new incident injections or held-out evaluation. See the
[v3 comparison](evaluation/pilot-v3-2026-10-27.md).

Direct GPT/DeepSeek integration is covered by controlled SDK and browser tests.
Earlier mixed-configuration DeepSeek calls included accepted outputs for each of the five snapshots across retained attempts, with their main observations inspected. The initial final-recovery response was rejected and a revised-prompt retry completed. Some causal hypotheses were weakly supported, and prompt versions/output budgets differed. Those selected successes do not override the later fixed-batch failures above; systematic semantic scoring remains pending. Live GPT inference has not been executed. Model catalogs
do not guarantee text/JSON compatibility, and direct providers require explicit
paid consent; no monetary spending limit is enforced by Cluster Brain.
