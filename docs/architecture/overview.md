# Architecture

Browser → same-origin Go REST API → informer cache → Kubernetes API.

The API serves the production Vite build and authenticates all /api/v1 requests. Health probes are anonymous and contain no cluster data. The only identity in the first release is a configured operator bearer token. It grants read access to the installation's inventory, independent of the service account's permissions. This is a private single-operator deployment, not a multi-tenant authorization solution.

Modules: `internal/cluster` owns dynamic client-go informers and recovery; `internal/inventory` defines public DTOs; `internal/topology` derives graph evidence; `internal/policy` authenticates and gates API operations; `internal/api` owns versioned HTTP contracts; `apps/web` renders live data. `cmd/api` configures lifecycle and connections.

Informers list/watch supported kinds without periodic API polling. HasSynced gates readiness. Watch errors are reported as timestamps; client-go reconnects and relists. Initial sync does not guarantee continuing freshness during a disconnected API; UI must retain this uncertainty. Cached raw objects are held in memory only. Responses whitelist fields: no Secret objects, ConfigMap payloads, annotations, environment variables, commands, raw specs or managedFields. Container images and condition reasons are visible operational metadata.

Graph edges carry their source: ownerReferences require matching UID and namespace; namespace membership is confirmed metadata; Service selector matches are inferred membership and do not prove traffic; EndpointSlice target references confirm published endpoints, not application call dependencies; Ingress service references are declared routing intent. ConfigMap/Secret reference nodes reveal names only and do not imply those objects exist.

`internal/ai` owns the provider interface, configuration, and investigation orchestration. `internal/tools` validates targets and retrieves bounded evidence; `internal/sanitize` handles text redaction. Ollama and OpenRouter adapters use their official Go SDKs and support cancellable SSE responses. OpenRouter defaults to free models, with paid routing gated by explicit configuration. Each investigation requires sharing consent. Optional related scope is resolved from confirmed same-namespace relationships, bounded to eight resources and three hops, fingerprinted for consent, and rechecked before tools run. Models choose tool names; the platform fixes targets and permissions. Current metrics run in a separate optional collector every 30 seconds, so upstream failures cannot block inventory readiness. See [AI configuration](../ai.md) and the [API contract](../api.md).

There is no durable history store or write gateway. Kubernetes stays read-only; PUT/POST only configure the application or request inference.
