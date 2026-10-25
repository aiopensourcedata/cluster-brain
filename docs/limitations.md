# Supported scope and remaining work

The dashboard supports inventory, deterministic health findings, topology, optional Ollama/OpenRouter investigations, and bounded Pod logs. Current constraints:

- Health findings cover selected container, Pod, Node, Deployment, Job and Service states. They are cached observations, not root-cause diagnoses or a complete health check. Endpoint absence requires initial Service/EndpointSlice sync. The overview shows at most 20; the findings API supports pagination. Watch errors can make findings stale.

- Providers are Ollama and OpenRouter; no other cloud or external K8sGPT/HolmesGPT adapters yet. OpenRouter free-model quotas, routing and privacy restrictions can make inference unavailable. Its SDK is beta and pinned. Investigations default to one target, with optional reviewed expansion to at most eight resources / three confirmed hops in the same namespace. The model selects bounded tools, not targets or API paths. Large scopes can omit/truncate evidence within context and 24-entry limits; stale inventories can miss relationships. Citation validation checks IDs, not the semantic truth of a claim. Redaction is best effort. The configured inference server may route data elsewhere.
- Provider configuration is in memory (environment/Secret defaults for restarts). Conversations stay in browser memory with at most six bounded prior messages sent per request; no durable conversations, shared sessions or investigation audit store yet.
- Pod logs require an opt-in feature flag and `get pods/log`. Viewer: 100 lines; API: up to 500 lines; both max 32 KiB / last hour. AI uses the first regular container, only with separate consent. No following, log persistence or aggregate multi-Pod log retrieval.
- Current CPU/memory samples require `features.metrics=true` and a compatible `metrics.k8s.io/v1beta1` API. Metrics are sampled every 30 seconds; samples older than two minutes are stale. No historical metrics, Prometheus, throttling, network, disk or cost integration. The collector caps each kind at 5000 samples and reports truncation.
- No history database, change feed, rollout timeline or incident persistence. Current deployment revision is metadata, not historical storage.
- No arbitrary resource types/CRDs, YAML/spec editor or writes. Sanitized summaries intentionally exclude potentially secret-bearing specifications.
- Installation-scoped shared operator/administrator token only; no OIDC, per-namespace browser authorization or individual audit identities. Namespace filters are navigation. AI has per-installation rate/concurrency limits, but general inventory/log APIs do not yet have per-client rate limits or a multitenant service guarantee.
- Browser inventory refresh uses REST every ten seconds; backend uses Kubernetes list/watch informers. AI answers stream over SSE. SSE inventory updates are deferred.
- Initial sync status does not establish current API reachability. Watch-error timestamps remain visible after reconnect. No watch-age SLO or resource-specific degraded readiness yet.
- Graph capped at 500 nodes / 2000 edges; namespace selector capped to first 200 namespaces in UI, while API pagination can retrieve the remainder. Graph type filtering hides other kinds and their edges. No service traffic/traces. Missing referenced objects are not fetched to prove existence.
- Snapshots are copied from the in-memory cache per request. This is suitable for an initial small cluster; large-cluster memory/performance and admission/API disablement behavior need measurement.
- Images are built locally; no published registry image, signed release, SBOM, Helm repository or supported upgrade compatibility policy yet.

See [testing](testing.md) for coverage and tested environments.
