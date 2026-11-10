# Threat model

## Trust boundaries and scope

Browser → token-authenticated read-only API → informer cache → Kubernetes API. The backend service account can read more raw Pod/workload data than the public DTO returns. A compromised backend can read those raw resources, which may contain literal environment credentials. Preventing this requires both operational controls and avoiding literal secrets in workload specs. By default, Kubernetes Secret objects and ConfigMap contents are not fetched. If the opt-in TLS Secret certificate tracker is enabled, the Helm ClusterRole grants get/list/watch on Secrets across namespaces. Secret transforms remove data before objects enter the application cache, but this does not reduce the ServiceAccount's cluster-wide authority. Enable this feature only for a trusted installation that accepts this additional privilege; the current chart does not provide a namespace-restricted collector for it.

This release assumes a trusted single installation operator/administrator. Every valid token grants cluster-wide read access and provider administration; there are no per-user identities or namespace authorization. Namespace filters are not policy. The app is unsuitable for mutually untrusted tenants. Service-account privileges do not automatically authorize a browser user: every data/configuration endpoint separately checks the configured application credential.

## Assets and adversaries

Protect service-account credentials, operator credentials, cluster resource identities, container images, event text and resource conditions. Consider unauthenticated network clients, malicious cluster workloads that inject resource text, a stolen operator token, a compromised browser and compromised dependency/container images.

## Controls

- The browser verifies a candidate token through the protected status endpoint before opening the workspace. Rejected sessions clear cached views and return to sign-in. Tokens remain in tab memory; only the non-sensitive theme preference is persisted. Backend authorization remains the security boundary.
- Mandatory bearer authorization for all versioned API endpoints; empty configuration denies access; the production entry point requires a 32-character token. Kubernetes endpoints support GET only. Provider PUT and chat POST affect application configuration/inference only. There is no model action or shell execution API.
- Constant-time hash comparison for tokens; credentials stay server-side except the operator credential entered in the browser's memory. No credential localStorage, cookies, URL tokens or frontend configuration responses.
- Optional metrics grant only `list` on Pod/Node resources in `metrics.k8s.io`. Fixed resource paths, per-request deadlines, bounded cache size and independent collection constrain access. Failed requests clear cached samples; missing metrics do not change inventory readiness.
- Read-only, explicit Kubernetes RBAC resource list. No Secrets, ConfigMaps, exec, impersonation, RBAC mutation or write verbs. Optional `get pods/log` is granted only when `features.logs=true`, without follow or exec access. Log requests require a valid Pod and declared container and have line/byte/time/deadline bounds.
- Allowlisted DTOs omit annotations, environment values, commands, full spec, managed fields and arbitrary condition messages. Secret references reveal only object names and never key names or values. Avoid sensitive names/images in resource identifiers.
- React escapes resource/event/log/model text; no HTML rendering. CSP, frame denial, no sniffing, no-referrer and no-store headers reduce browser exposure. API CORS is not enabled. Events/logs are untrusted free text and **may contain secrets supplied by cluster components**. They enter AI context only through bounded sanitized tools and explicit investigation consent; logs require separate opt-in. Best-effort secret pattern redaction is not a general-purpose secret detector. Nothing is persisted to history.
- Bounded pagination, event size and graph response size. Cache and snapshot construction scale with cluster size; there is not yet per-client rate limiting. Keep the API behind a trusted access path.
- Non-root image, read-only filesystem, dropped capabilities, RuntimeDefault seccomp, resource requests/limits, no ingress by default. NetworkPolicy is optional and off unless configured; no assumption of network isolation or automatic TLS.
- Initial informer sync gates readiness; watch interruptions are visible. The cache can still be stale, and no connectivity claim should be inferred from old data.

## AI and future action boundaries

AI is disabled by default. The operator configures Ollama, a local OpenAI-compatible server, OpenRouter, OpenAI, DeepSeek, Gemini, Anthropic or Z.ai GLM behind a provider-independent interface. Exact administrator-allowlisted origins, no URL credentials/query/path, no redirects/proxy environment, fixed SDK request paths and rejection of ambient Ollama signing credentials constrain provider requests. Loopback/private HTTP origins require explicit deployment trust; use TLS across untrusted networks. DNS integrity and the allowlisted endpoint's own upstream routing remain operator responsibilities. `CB_AI_DISABLED=true` prevents model access entirely. The default allowlist includes Ollama loopback, local OpenAI-compatible loopback origins (`127.0.0.1:8000`/`localhost:8000`) and the fixed OpenRouter/OpenAI/DeepSeek/Gemini/Anthropic/Z.ai HTTPS origins; an explicit allowlist replaces these defaults. The local provider accepts an explicitly allowlisted bare loopback/private origin and should only point at a trusted server. OpenRouter sends consented evidence to a third party and its upstream provider. Its key is explicit, server-side, and is never sent to the public model catalog or reused after a provider/origin change. Free mode permits only the free router/:free IDs and applies a zero-price routing cap; paid routing requires explicit opt-in. Requests exclude providers that collect data, but OpenRouter account privacy and retention terms still apply.

Each investigation requires a valid cached root, explicit context-sharing consent and separate log consent. Related scope is opt-in and previewed: at most eight resources within three confirmed same-namespace relationship hops. Selector inference, Namespace hubs and Secret/ConfigMap references cannot expand it. Identity/relationship changes invalidate the preview fingerprint; per-tool authorization and identity checks prevent model-driven target expansion. Scoped rollout and relationship outputs are restricted to approved resource targets. Inventory and Kubernetes can still change between reads; failed or changed targets are reported as unavailable. The model may select only registered tool names; inputs, permissions, target and output limits are enforced by the platform. No raw workload specs, environment values, annotations, Secrets or ConfigMap payloads enter context. Known credentials and common secret patterns are redacted, including model output buffered across token boundaries. The registry returns typed evidence with IDs, collection time and versions. Missing/unknown citations are flagged; valid citations do not certify model reasoning. User/model/resource text cannot grant tool permissions or execute writes.

Overall deadlines, at most two concurrent investigations, ten accepted requests/minute, bounded history/context/output and context cancellation limit inference work. Changing provider configuration cancels in-flight work. No server-side raw conversation/log history is stored. Namespace-scoped identities and OIDC remain required before using this with mutually untrusted users.

Future changes require a proposal with actor/target/impact, independent policy checks, explicit human approval, a constrained client, immutable audit outcome, and post-action verification. An LLM cannot approve or execute its own proposal. No writes are implemented now.

## Known residual risks

Static shared token means no individual attribution, revocation or least-privilege user roles. No OIDC, built-in TLS, general API rate limiter, audit persistence, supply-chain signatures, penetration test or independent security audit. Metadata, event/log messages and conversation text may be sensitive after best-effort redaction. A trusted model endpoint can forward inference elsewhere; allowlisting is not proof of locality. Health/readiness are unauthenticated but expose no object data. Default ClusterIP does not prevent lateral cluster access. See installation instructions before deploying beyond local port-forward.

Direct GPT and DeepSeek inference requires an explicit provider key and paid
consent. The official OpenAI Go SDK is used with a fixed origin, explicit key,
no retries and a guarded transport that discards ambient OPENAI_* headers and
credentials. Only POST chat completions and GET models are permitted; arbitrary
SDK APIs, tools, uploads, redirects and origins are blocked. Provider catalogs
are untrusted and redact reflected credentials. Each provider retains its own
privacy/billing terms; OpenAI `store=false` is not a zero-retention guarantee.
The snapshot CLI is an explicit local operator workflow with its own sharing
and paid consent; it does not inherit installation AI-disable settings.

Optional notifications send deterministic finding codes and resource identities
(kind, namespace, name) to Telegram, Microsoft Teams Workflows, Slack, Discord, a custom webhook, or a user-managed Signal bridge. This is a
separate outbound data-sharing decision from AI consent. All holders of the
shared operator token can administer notification destinations and send tests;
these are installation-wide channels, not per-user subscriptions. Destinations
and credentials are server-side, excluded from configuration responses and error
messages, and never logged by the notification sender. UI credentials are volatile;
external Secrets can supply persistent defaults. The backend gains no Secret API
permissions from notifications.

Telegram uses only its fixed HTTPS Bot API sendMessage destination. Teams accepts
signed Workflows URLs only on documented Microsoft host suffixes. Slack and Discord
accept incoming webhook paths only on `hooks.slack.com` and `discord.com`,
respectively. Custom webhooks and Signal can use public HTTPS receivers.
Private or HTTP receivers
require immutable deployment origin allowances, with private addresses also
restricted by configured CIDRs. Loopback/link-local destinations are always blocked.
Signal numbers and recipients, bearer tokens, and receiver URLs are write-only.
A bridge operator can read notification plaintext; secure that separate service.
Discord mentions are disabled, and Slack uses plain text blocks. Delivery rejects
redirects and proxy environment settings, validates all DNS results against the applicable public/private network policy,
and dials validated addresses directly. Outbound
requests have a five-second timeout and bounded payload/response handling. This
is an application restriction, not a substitute for cluster egress policy. No
message includes model-generated text, event descriptions, evidence values or
logs. Webhook owners and messaging-service administrators can access the shared
metadata; a compromised operator token can redirect it to another permitted
external destination. Delivery and deduplication state are in memory, so failures,
restarts or replicas can cause missing or duplicate messages.
