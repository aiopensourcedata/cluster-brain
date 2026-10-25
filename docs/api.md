# REST contract (v1)

All `/api/v1` endpoints require `Authorization: Bearer <CB_AUTH_TOKEN>`. Kubernetes inventory endpoints support GET only. Provider settings use PUT and investigations use POST; neither modifies Kubernetes. JSON request bodies require `Content-Type: application/json`, reject unknown fields and are limited to 24 KiB. Errors: `{"error":{"code":"unauthorized","message":"..."}}`. No CORS access is enabled. Public health endpoints reveal no inventory. This milestone has a single installation-scoped operator/administrator identity. Namespace filters select data, not identity permissions.

| Endpoint | Contract |
|---|---|
| `/healthz` | Process alive, 200 |
| `/readyz` | 200 after all required informers have initially synced; otherwise 503 |
| `/api/v1/status` | Version, per-kind initial sync state, last watch-error timestamps, AI/metrics/history availability |
| `/api/v1/overview?namespace=` | Kind counts, Pod/Node status distributions, first 100 workload summaries with truncation flag, most recent warning events |
| `/api/v1/resources?namespace=&kind=&search=&status=&limit=100&offset=0` | `{items,total,limit,offset}`; 1–200 items per page, stable kind/namespace/name order within a snapshot. Exact kind/status, case-insensitive name substring. Offset pagination is best effort during mutations. |
| `/api/v1/resource?kind=Pod&namespace=default&name=example` | `{resource,events}`; 404 when absent, 400 if missing kind/name. Events matched by resource UID. |
| `/api/v1/events?namespace=` | `{items}`; most recent 100 cached core/v1 Events, messages at most 2048 bytes |
| `/api/v1/topology?namespace=` | `{nodes,edges,truncated,notice}`; at most 500 nodes / 2000 edges. Edge has source/target resource ID, evidence, confidence (`confirmed` or `inferred`). |
| `GET /api/v1/logs?namespace=&name=&container=&lines=100&previous=false` | Optional, installation-gated Pod logs; 1–500 lines, max 32 KiB, last hour, ten-second deadline. `{text,truncated,notice}` with best-effort redaction. |
| `GET /api/v1/ai/config` | `{available,enabled,provider,model,endpoint,contextTokens,allowPaidModels,credentialConfigured,allowedEndpoints,logsEnabled,notice}`. Never returns keys. |
| `PUT /api/v1/ai/config` | `{enabled,provider:"ollama"\|"openrouter",model,endpoint,contextTokens?:4096,allowPaidModels?:false,apiKey?}`. Context 2048–16384, operator only, exact endpoint allowlist, in-memory configuration. OpenRouter requires a key when enabled and a free router/variant unless paid models are explicitly allowed. Blank keys preserve credentials only for the same saved provider/origin; disabling erases them. |
| `GET /api/v1/ai/models?provider=` | `{items:[model IDs],models:[{id,name,free,contextLength?}]}`. At most 100 installed Ollama models, or 500 OpenRouter text models sorted free first. Optional provider selects the public OpenRouter catalog before saving; Ollama must be saved first. Operator authorization and endpoint allowlist apply. |
| `POST /api/v1/ai/chat` | `{question,target:{kind,namespace,name},shareContext:true,includeLogs:false,history?:[{role,content}]}`. SSE `progress`, `evidence`, `observation`, `token`, `done`, `error`; observations are platform-derived facts with an evidence ID, separate from generated interpretation. Explicit target and consent, deadline/cancellation/concurrency/rate/context/output bounds. |

Resource DTO: `id`, `kind`, `namespace`, `name`, Kubernetes `version`, `created`, `status`, `conditions[{type,status,reason}]`, `containers[{name,image}]`, optional deployment `revision`. ID is `Kind/namespace/name` (empty namespace for cluster resources). Conditions exclude arbitrary messages. Pod Running becomes Ready/NotReady using its Ready condition. Unknown and incomplete states remain visible.

Details are **sanitized summaries**, not full Kubernetes YAML. There is no Secret or ConfigMap content endpoint, Kubernetes write API, durable history endpoint or metrics integration yet. The UI refreshes inventory snapshots every 10 seconds; Kubernetes synchronization itself uses watches. AI answers use a separate cancellable SSE stream with JSON event payloads. Mid-stream failures use an `error` event; incomplete streams must not be treated as successful. See [AI configuration and evidence](ai.md). Status is initial-sync readiness, not an API availability SLA. Last watch errors remain visible after reconnect; they are historical warnings.
