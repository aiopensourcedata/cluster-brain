# Incremental implementation

1. Inspect empty workspace and tools; evaluate upstream projects; record standalone decision.
2. Establish Go API, React UI, explicit API contract, token authorization, graceful shutdown, health/readiness and Helm packaging.
3. Deliver informer-backed inventory, sanitized details/events, evidence-derived topology and graph UI. Keep app functional with AI disabled.
4. Verify unit and fake Kubernetes integration tests; build frontend/backend/image; install on a disposable kind cluster; test read-only RBAC, denied access, synchronization and uninstall/upgrade path.
5. Add provider interface, maintained SDK adapter, authorized bounded tool registry, evidence citations and cancellable streaming together. Test provider failure and injection/data-sharing boundaries before enabling configuration in the UI.
6. Add optional durable history, namespace identities/OIDC and observability adapters. Keep cluster operations disabled until the approval/audit gateway has independent tests.

## First milestone acceptance

An OCI image installs with Helm into a tested Kubernetes version; UI uses real nodes, namespaces and workloads; detail/event browsing and verified topology work; token authentication and read-only Kubernetes permissions are enforced; tests and actual installation verification are recorded; missing metrics/AI/history have explicit unavailable states. No mock data or dependency on AI/PostgreSQL. Remaining work is recorded without marking it complete.
