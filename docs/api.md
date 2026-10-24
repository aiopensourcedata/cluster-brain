# REST contract (v1)

All `/api/v1` endpoints require `Authorization: Bearer <CB_AUTH_TOKEN>`. Only GET is supported. Errors: `{"error":{"code":"unauthorized","message":"..."}}`. No CORS access is enabled. Public health endpoints reveal no inventory. This milestone has a single installation-scoped operator identity. Namespace filters select data, not identity permissions.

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

Resource DTO: `id`, `kind`, `namespace`, `name`, Kubernetes `version`, `created`, `status`, `conditions[{type,status,reason}]`, `containers[{name,image}]`, optional deployment `revision`. ID is `Kind/namespace/name` (empty namespace for cluster resources). Conditions exclude arbitrary messages. Pod Running becomes Ready/NotReady using its Ready condition. Unknown and incomplete states remain visible.

Details are **sanitized summaries**, not full Kubernetes YAML. There is no Secret or ConfigMap content endpoint, log endpoint, write API, AI chat API, history endpoint or metrics integration yet. The UI refreshes its API snapshot every 10 seconds; Kubernetes synchronization itself uses watches. Status is initial-sync readiness, not an API availability SLA. Last watch errors remain visible after reconnect; they are historical warnings.
