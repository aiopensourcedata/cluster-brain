# Architecture

Browser → same-origin Go REST API → informer cache → Kubernetes API.

The API serves the production Vite build and authenticates all /api/v1 requests. Health probes are anonymous and contain no cluster data. The only identity in the first release is a configured operator bearer token. It grants read access to the installation's inventory, independent of the service account's permissions. This is a private single-operator deployment, not a multi-tenant authorization solution.

Modules: `internal/cluster` owns dynamic client-go informers and recovery; `internal/inventory` defines public DTOs; `internal/topology` derives graph evidence; `internal/policy` authenticates and gates API operations; `internal/api` owns versioned HTTP contracts; `apps/web` renders live data. `cmd/api` configures lifecycle and connections.

Informers list/watch supported kinds without periodic API polling. HasSynced gates readiness. Watch errors are reported as timestamps; client-go reconnects and relists. Initial sync does not guarantee continuing freshness during a disconnected API; UI must retain this uncertainty. Cached raw objects are held in memory only. Responses whitelist fields: no Secret objects, ConfigMap payloads, annotations, environment variables, commands, raw specs or managedFields. Container images and condition reasons are visible operational metadata.

Graph edges carry their source: ownerReferences require matching UID and namespace; namespace membership is confirmed metadata; Service selector matches are inferred membership and do not prove traffic; EndpointSlice target references confirm published endpoints, not application call dependencies; Ingress service references are declared routing intent. ConfigMap/Secret reference nodes reveal names only and do not imply those objects exist.

No SQL store, history engine, AI provider or write gateway is enabled in this milestone. Future history should store allowlisted diffs/revisions, timestamps and evidence IDs with retention, never raw Secrets or unrestricted logs. Future AI should operate through typed tools with per-call authorization, bounded results, deadlines, cancellation and explicit external-sharing consent. Treat cluster text as untrusted evidence. A model cannot create authorization. Future writes require a separate proposal → policy → human approval → execution → audit → verification boundary.
