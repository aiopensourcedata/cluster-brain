# Supported scope and remaining work

This release implements the first read-only foundation. It is not a complete production control plane.

- No AI orchestration/provider SDK, model settings, chat, investigations, conversations or automated tool calls. The AI page explicitly shows a disabled state. Next milestone: one SDK provider with bounded typed tools, validated evidence references, streaming/cancellation, provider failure tests and sharing policy.
- No logs endpoint yet; no pod/log permission is granted. Log redaction and explicit data-sharing policy must precede AI log retrieval.
- No metrics integration; utilization is unavailable. No invented CPU/memory data.
- No history database, change feed, rollout timeline or incident persistence. Current deployment revision is metadata, not historical storage.
- No arbitrary resource types/CRDs, YAML/spec editor or writes. Sanitized summaries intentionally exclude potentially secret-bearing specifications.
- Installation-scoped shared token only; no OIDC, per-namespace browser authorization or audit identities. Namespace filters are navigation. No rate limiting or multitenant service guarantee.
- Browser refresh uses REST every ten seconds; backend uses Kubernetes list/watch informers. SSE browser updates are deferred.
- Initial sync status does not establish current API reachability. Watch-error timestamps remain visible after reconnect. No watch-age SLO or resource-specific degraded readiness yet.
- Graph capped at 500 nodes / 2000 edges; namespace selector capped to first 200 namespaces in UI, while API pagination can retrieve the remainder. Graph type filtering hides other kinds and their edges. No service traffic/traces. Missing referenced objects are not fetched to prove existence.
- Snapshots are copied from the in-memory cache per request. This is suitable for an initial small cluster; large-cluster memory/performance and admission/API disablement behavior need measurement.
- Images are built locally; no published registry image, signed release, SBOM, Helm repository or supported upgrade compatibility policy yet.

See `docs/verification.md` for executed checks and environmental limitations. No unexecuted check should be treated as passed.
