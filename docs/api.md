# REST contract (v1)

All `/api/v1` endpoints require `Authorization: Bearer <CB_AUTH_TOKEN>`. Kubernetes inventory endpoints support GET only. Provider settings use PUT and investigations use POST; neither modifies Kubernetes. JSON request bodies require `Content-Type: application/json`, reject unknown fields and are limited to 24 KiB. Errors: `{"error":{"code":"unauthorized","message":"..."}}`. No CORS access is enabled. Public health endpoints reveal no inventory. This milestone has a single installation-scoped operator/administrator identity. Namespace filters select data, not identity permissions.

| Endpoint | Contract |
|---|---|
| `/healthz` | Process alive, 200 |
| `/readyz` | 200 after all required informers have initially synced; otherwise 503 |
| `/api/v1/status` | Version, per-kind initial sync state, last watch-error timestamps, AI/metrics/history availability |
| `GET /api/v1/metrics?kind=&namespace=&name=&limit=100&offset=0` | Optional current Pod/Node samples: `{status,reason,items,total,kinds,notice}`. 1–200 items/page. Samples contain timestamp/window, CPU millicores/memory bytes, container usage, configured requests/limits and Node allocatable values; missing quantities are null. Status: disabled/unavailable/partial/available/stale. No upstream request occurs on this route. Requires operator authentication. |
| `GET /api/v1/findings?namespace=&kind=&severity=&limit=100&offset=0` | `{items,total,partial,notice}`. Deterministic health rules, critical/warning severity, 1–200 results/page, nonnegative offset. Each item includes code, title, sanitized resource summary/version, field/value/container evidence and next steps. Requires operator authentication. No AI required. |
| `/api/v1/overview?namespace=` | Kind counts, Pod/Node status distributions, first 100 workload summaries with truncation flag, most recent warning events, first 20 health findings with total/partial status |
| `/api/v1/resources?namespace=&kind=&search=&status=&limit=100&offset=0` | `{items,total,limit,offset}`; 1–200 items per page, stable kind/namespace/name order within a snapshot. Exact kind/status, case-insensitive name substring. Offset pagination is best effort during mutations. |
| `/api/v1/resource?kind=Pod&namespace=default&name=example` | `{resource,events}`; 404 when absent, 400 if missing kind/name. Events matched by resource UID. |
| `/api/v1/events?namespace=` | `{items}`; most recent 100 cached core/v1 Events, messages at most 2048 bytes |
| `/api/v1/topology?namespace=` | `{nodes,edges,truncated,partial,notice}`; at most 500 nodes / 2000 edges. `partial` is true when inventory synchronization is incomplete or a watch warning is recorded; missing edges may be temporary. Edge has source/target resource ID, evidence, confidence (`confirmed` or `inferred`). |
| `GET /api/v1/logs?namespace=&name=&container=&lines=100&previous=false` | Optional, installation-gated Pod logs; 1–500 lines, max 32 KiB, last hour, ten-second deadline. `{text,truncated,notice}` with best-effort redaction. |
| `GET /api/v1/ai/config` | `{available,enabled,provider,model,endpoint,contextTokens,allowPaidModels,credentialConfigured,allowedEndpoints,logsEnabled,notice}`. Never returns keys. |
| `PUT /api/v1/ai/config` | `{enabled,provider:"ollama"\|"local"\|"openrouter"\|"openai"\|"deepseek"\|"gemini"\|"anthropic"\|"glm",model,endpoint,contextTokens?:4096,allowPaidModels?:false,apiKey?}`. Context 2048–16384, operator only, exact endpoint allowlist, in-memory configuration. OpenRouter requires a key when enabled and a free router/variant unless paid models are explicitly allowed. OpenAI/DeepSeek/Gemini/Anthropic/Z.ai require a key, their fixed HTTPS origin and `allowPaidModels:true` when enabled. Blank keys preserve credentials only for the same saved provider/origin; disabling erases them. |
| `GET /api/v1/ai/models?provider=` | `{items:[model IDs],models:[{id,name,free,contextLength?}]}`. At most 100 installed Ollama models, or 500 OpenRouter text models sorted free first. Optional provider selects the public OpenRouter catalog before saving; Ollama/OpenAI/DeepSeek must be saved first. Direct cloud catalogs require their own saved credential and return at most 100 model IDs. Operator authorization and endpoint allowlist apply. |
| `GET /api/v1/ai/scope?kind=&namespace=&name=` | `{root,resources,relationships,version,truncated,partial,notice}`. Preview at most eight resources within three confirmed relationship hops in the same namespace. Selector inference, Namespace hubs and Secret/ConfigMap references do not expand scope. Version fingerprints resource identities and relationships; routine status changes do not invalidate it. Requires authenticated read access. |
| `POST /api/v1/ai/chat` | `{question,target:{kind,namespace,name},shareContext:true,includeLogs:false,includeRelated?:false,scopeVersion?:preview.version,history?:[{role,content}],retrievalStrategy?,evidenceBudgetBytes?,maxToolCalls?,responseFormat?}`. SSE `run`, optional `scope`, `progress`, `evidence`, `retrieval`, `observation`, `diagnosis`, `token`, `done`, `error`; observations are platform-derived facts with an evidence ID, separate from generated interpretation. Explicit target and consent, deadline/cancellation/concurrency/rate/context/output bounds. Related investigations require the preview version; scope changes return 409 before streaming. Collection caps evidence at 24 entries, including explicit collection-limit metadata. See [retrieval controls and reports](retrieval.md). |

Resource DTO: `id`, `kind`, `namespace`, `name`, Kubernetes `version`, `created`, `status`, `conditions[{type,status,reason}]`, `containers[{name,image}]`, optional deployment `revision`. ID is `Kind/namespace/name` (empty namespace for cluster resources). Conditions exclude arbitrary messages. Pod Running becomes Ready/NotReady using its Ready condition. Unknown and incomplete states remain visible.

Details are **sanitized summaries**, not full Kubernetes YAML. There is no Secret or ConfigMap content endpoint, Kubernetes write API, or durable history endpoint. The UI refreshes inventory snapshots every 10 seconds; Kubernetes synchronization itself uses watches. AI answers use a separate cancellable SSE stream with JSON event payloads. Mid-stream failures use an `error` event; incomplete streams must not be treated as successful. See [AI configuration and evidence](ai.md). Status is initial-sync readiness, not an API availability SLA. Last watch errors remain visible after reconnect; they are historical warnings.

The additive `run` event identifies a versioned investigation without disclosing
credentials, endpoints, or question/history text. Tool evidence includes optional
`uid` and `source` provenance in addition to `version` and `collectedAt`; optional
`observation` records upstream `observedAt`, `windowSeconds` and `basis` for metrics
samples. Missing observation timing means unknown freshness. Version and UID
describe the target, not every nested observation. Single-resource tools pin the
initial UID before each invocation; replacement objects produce unavailable
evidence. `done` and `error`
include server `finishedAt` timestamps. Errors before run metadata may have no
capturable run. Clients should ignore unknown event names. See the
[bundle contract and capture CLI](investigations.md) for fields and limitations.

Retrieval defaults to `status-first-v1`; `priority-v1` is opt-in. Optional
`evidenceBudgetBytes` is 512–32768 and can only reduce the computed allowance;
`maxToolCalls` is 1–23. Omitted/zero limits use server defaults. Unknown strategies
or invalid limits return 400 before streaming. `run.retrievalStrategy` and the
`retrieval` event expose the effective policy, attempts, omissions, serialized
evidence byte counts and collection timings. Both strategies use the same budgets
and existing UID/consent checks. Version rechecks cannot expand scope.

`responseFormat` accepts omitted/empty/`text` or opt-in `structured-v1`; other values
return 400 before streaming. Structured output is validated before emitting one
`diagnosis` object and its readable `token` projection. Invalid model output emits
`error` without unvalidated interpretation text. Schema/reference checks do not
establish semantic correctness or grant permissions. See the versioned
[diagnosis contract](structured-answers.md) for limits and abstention rules.

New AI streams identify `run.mode: investigation`. Offline scenario artifacts use
`run.mode: evidence-only` and cannot contain provider settings, model output or
diagnosis. Legacy bundles may omit the field. The scenario controller has no HTTP
endpoint and does not change the API's Kubernetes permissions.

## Notifications

All notification endpoints require the installation operator token, including
configuration reads and test delivery. They do not change Kubernetes state.

- `GET /api/v1/notifications/config`: returns settings, credential-presence flags,
  and each channel's last attempt/success/status. Never returns bot tokens or the
  webhook URLs. `accepted` means the destination accepted the HTTP
  request, not that a person received it.
- `PUT /api/v1/notifications/config`: accepts `enabled`, `shareMetadata`,
  `telegramEnabled`, `teamsEnabled`, `slackEnabled`, `discordEnabled`, `customEnabled`, `signalEnabled`, `chatId`, `minimumSeverity` (`critical` or
  `warning`, which includes critical), `namespaces` (up to 20; empty means all),
  and `repeatMinutes` (5–1440). Optional write-only `telegramToken` and
  `teamsWebhook`, `slackWebhook`, `discordWebhook`, `customWebhook`, `customToken`,
  `signalWebhook`, and `signalToken` replace credentials; empty/omitted values preserve them.
  `clearTelegram`/`clearTeams`/`clearSlack`/`clearDiscord`/`clearCustom`/`clearSignal` explicitly remove credentials. Disable notifications
  or the affected channel before clearing its credential. Enabled delivery needs
  explicit metadata-sharing consent and configured enabled destinations.
- `POST /api/v1/notifications/test`: accepts `{"channel":"telegram"}` or `teams`, `slack`, `discord`, `custom`, `signal`.
  Sends a fixed test message without resource data using the saved configuration.
  Disabled channels cannot send tests. Tests and automatic delivery share a
  once-per-30-seconds limit per channel; requests have a five-second deadline.

Slack and Discord incoming webhook URLs are restricted to provider-owned hosts.
Long digests are truncated to fit provider message limits; Discord mentions and
embeds are disabled. Custom webhooks accept public HTTPS destinations on port 443. Private or HTTP
receivers additionally require deployment-level allowed origins; private IPs
must match deployment CIDRs. Redirects, loopback, and link-local access are blocked.

Custom webhook payloads use `{"schemaVersion":"v1","source":"cluster-brain","message":"..."}`.
`customToken` and `signalToken` are optional bearer tokens. Signal connects to a
separately managed signal-cli-rest-api `/v2/send` endpoint. Write-only `signalNumber`
(E.164) and `signalRecipients` (1–10 E.164 phone numbers or `group.` IDs) configure
its destination. Empty values preserve saved connection fields. Explicit clear
flags remove the complete connection, including bearer tokens and Signal numbers.
No endpoint, bearer token, or Signal phone/group identity is returned by config.
UI settings remain volatile; use deployment Secrets for restart persistence.

Every 30 seconds the worker scans synchronized cached inventory for deterministic
findings. An incomplete initial sync or any historical watch warning suppresses
notifications; the existing watch-health limitations apply. Filters are enforced
server-side. Each channel receives at most ten finding codes and resource
identities per digest, with repeats suppressed for the configured interval.
Evidence values, event messages, logs and AI outputs are excluded. Deduplication
is in memory and capped at 5000 entries per channel; restarting, editing settings
or reaching that cap can repeat alerts. There are no recovery messages, immediate
retries, durable delivery guarantees or individual subscriptions. Failed findings
remain eligible on later scans; a channel failure does not block the other.
