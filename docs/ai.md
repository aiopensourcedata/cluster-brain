# AI providers and bounded logs

Cluster Brain supports Ollama, a local OpenAI-compatible server, OpenRouter, direct OpenAI GPT, DeepSeek, Google Gemini, Anthropic Claude and Z.ai GLM models. Ollama uses its official MIT-licensed SDK; OpenRouter uses its official Apache-2.0 SDK. Local, OpenAI, DeepSeek, Gemini and Z.ai GLM share the official Apache-2.0 OpenAI Go SDK, pinned at v3.86.0. Anthropic uses its native official Apache-2.0 Go SDK, pinned at v2.4.0. Dependencies are pinned in go.mod and license copies are in [THIRD_PARTY_LICENSES.txt](../THIRD_PARTY_LICENSES.txt). **Go 1.26.10+** is required; the Dockerfile supplies it. Ollama models must already be installed. Cluster Brain never pulls a model, runs a shell, or sends a write request to Kubernetes.

## Local backend

Start Ollama separately. Its API normally listens on 11434; a frontend such as Open WebUI on 8080 is a different service and must not be used as the Ollama API endpoint.

```sh
export KUBECONFIG=/path/to/development-kubeconfig
export CB_AUTH_TOKEN="$(openssl rand -hex 32)"
export CB_LOGS_ENABLED=true
./bin/cluster-brain
```

The Go API defaults to 8081. Set `CB_LISTEN=127.0.0.1:18081` if you need another free local port. In Settings, select Ollama and the approved endpoint, enter an installed model (for example `gemma3:1b` if it is installed), enable investigations and save. “Check saved connection / models” lists models at the saved endpoint without generating text or downloading anything. Local Ollama normally needs no API key; an authenticated reverse proxy may require one. The password field is sent once to the backend, cleared on success and never populated from an API response.

Runtime configuration is in process memory. To preserve it across restarts, set `CB_AI_ENABLED=true`, `CB_AI_MODEL`, `CB_AI_ENDPOINT` and `CB_AI_ALLOWED_ENDPOINTS` in your deployment environment. An optional `CB_AI_API_KEY` should come from a secret manager, not a source file. `CB_AI_DISABLED=true` hard-disables model access and prevents the UI from enabling it. Disable/unset ambient `OLLAMA_AUTH` in the **Cluster Brain process**; this prevents the SDK from using a user's ambient Ollama signing key. No change to the Ollama server's authentication settings is required.

Endpoint configuration is restricted to exact origins in the administrator allowlist; URL userinfo, paths, queries and redirects are rejected. No proxy environment or automatic cloud authentication is used. The endpoint's operator still controls where inference actually runs. Ollama cloud aliases ending in `-cloud` or containing `:cloud` are rejected, but a trusted endpoint could still route requests externally. Use a server/network configuration appropriate for your data.

## Local OpenAI-compatible server

Select **Local OpenAI-compatible** in Settings and enter a bare origin such as
`http://127.0.0.1:8000` (the adapter appends `/v1`). Enter the model ID returned
by `GET /v1/models`; for the local Qwen3.6 server this is `qwen3.6-colibri`.
Loopback servers usually need no API key. The endpoint must be in the
administrator allowlist; the default allowlist includes
`http://127.0.0.1:8000` and `http://localhost:8000`.

The local provider does not send OpenAI `response_format` grammars because some
local engines reject them. Structured answers still use a JSON instruction and
the platform's schema/reference validation. Local servers may be much slower
than hosted models; set a longer provider deadline with
`CB_AI_DEADLINE_SECONDS` (30–3600) for the API, `-deadline-seconds` for
`live-compare`, or `-deadline-seconds` for snapshot diagnosis. The deadline is
recorded in live comparison manifests.

Local endpoints are trusted infrastructure: the operator controls where the
server routes requests, and cluster evidence leaves the process only after
per-investigation consent.

## OpenRouter

1. Create a key at [OpenRouter API keys](https://openrouter.ai/settings/keys).
2. Open **Settings → AI provider**, select **OpenRouter**, and keep the default `openrouter/free` model. Use **Load OpenRouter models** to fetch the current catalog; only free text models are shown unless paid models are explicitly enabled.
3. Enter your key in **OpenRouter API key**, enable AI investigations, and save. The field clears after saving. The key remains on the server and is never returned by configuration or model APIs, or placed in browser storage.
4. Open a resource, choose **Investigate**, and approve sharing its sanitized context. This sends evidence to OpenRouter and an upstream provider. Logs require separate consent.

`openrouter/free` chooses an available free model. You may select a specific `:free` variant instead. Free mode also sends a zero-price routing cap; it never automatically falls back to a paid model. Free availability, quotas and account restrictions can change. Each investigation normally makes two model requests: planning and answering. Rate-limit failures remain visible; the application does not automatically retry them. Paid IDs require **Allow paid models and paid routing** (or `CB_AI_ALLOW_PAID_MODELS=true` / `ai.allowPaidModels=true`). Check pricing in OpenRouter before opting in.

The model list is public and can be loaded before saving a key; that request sends no key or cluster data. Inference always requires a key. Requests use `provider.data_collection=deny`, which can reduce available routes; this is not a zero-retention guarantee. Review your OpenRouter account privacy settings and upstream terms. See [free models](https://openrouter.ai/docs/guides/routing/model-variants/free), [provider routing](https://openrouter.ai/docs/guides/routing/provider-selection), and [data collection](https://openrouter.ai/docs/guides/privacy/data-collection).

The default endpoint allowlist includes Ollama loopback origins, local OpenAI-compatible loopback origins (`http://127.0.0.1:8000` and `http://localhost:8000`) and the fixed HTTPS origins for OpenRouter, OpenAI, DeepSeek, Gemini, Anthropic and Z.ai. If `CB_AI_ALLOWED_ENDPOINTS` / `ai.allowedEndpoints` is set, it **replaces** those defaults: add the OpenRouter origin to allow this provider. OpenRouter is restricted to that HTTPS origin. The local provider accepts an explicitly allowlisted bare loopback/private origin; arbitrary public OpenAI-compatible endpoints are not enabled by default. Switching providers or endpoints clears the previous credential; disabling AI erases it. Runtime settings are lost on backend restart. For persistent configuration, set `CB_AI_PROVIDER=openrouter`, `CB_AI_ENABLED=true`, `CB_AI_MODEL=openrouter/free`, and supply `CB_AI_API_KEY` through a secret manager.

## Direct GPT and DeepSeek

| Settings provider | Provider ID | Fixed origin | Default model |
|---|---|---|---|
| OpenAI (GPT) | `openai` | `https://api.openai.com` | `gpt-5.4-mini` |
| DeepSeek | `deepseek` | `https://api.deepseek.com` | `deepseek-flash` |

1. Obtain an API key from your own provider account: [OpenAI keys](https://platform.openai.com/api-keys) or [DeepSeek keys](https://platform.deepseek.com/api_keys).
2. In **Settings → AI provider**, select **OpenAI (GPT)** or **DeepSeek**. Keep its fixed approved HTTPS origin and choose a model available to your account.
3. Enter the provider key, check **Allow paid inference**, enable AI, and save. The key field clears on success. Direct inference is billed by that provider; Cluster Brain does not enforce a monetary spending limit.
4. Use **Check saved connection / models** to list models using the saved credential. GPT discovery filters out known image, audio, realtime, search and embedding model families; returned IDs are not a guarantee of chat/JSON compatibility. You can enter a compatible model ID manually.
5. Open a resource investigation and explicitly approve sharing its bounded evidence. Logs still require a separate opt-in. Structured interpretation is available through the existing checkbox.

A dashboard investigation normally makes a planning request and an answer
request; saved-snapshot diagnosis makes one interpretation request.

Provider switches require a fresh key and new paid consent. A blank key preserves
only the same saved provider/origin. No `OPENAI_*` ambient key, base URL, project,
organization or custom headers are forwarded by the SDK transport. The server
uses only the explicit key and its fixed API paths. Catalogs are authenticated
for these two providers: save the selected provider before loading models.

Chat Completions is used for these bounded, text-only investigations; neither
provider receives executable tool definitions. OpenAI requests set `store=false`,
use `max_completion_tokens`, and avoid temperature overrides. GPT-5.4/5.5 models
use `reasoning_effort=none`; other GPT models use their own defaults. Reasoning
can consume the output budget, and unsupported models/parameters fail visibly.
DeepSeek requests use `max_tokens` and disable thinking for bounded latency and
visible output. JSON mode is requested for tool selection and structured answers;
returned claims still pass platform reference/shape checks. No provider response
can change targets, grant authorization or execute a write.

Default model names were checked on 2026-10-26 against the official
[GPT-5.4 Mini model page](https://developers.openai.com/api/docs/models/gpt-5.4-mini),
[OpenAI Chat Completions reference](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create),
[DeepSeek API overview](https://api-docs.deepseek.com/) and
[DeepSeek Chat Completions reference](https://api-docs.deepseek.com/api/create-chat-completion/).
Account availability and provider aliases can change. Direct provider retention
and privacy policies apply; `store=false` is not a zero-retention guarantee.

For persistent settings use `CB_AI_PROVIDER=openai` or `deepseek`,
`CB_AI_ENABLED=true`, `CB_AI_ALLOW_PAID_MODELS=true`, your model and a
Secret-backed `CB_AI_API_KEY`. When `CB_AI_ALLOWED_ENDPOINTS` is explicit, include
the corresponding fixed origin. The existing API-disable policy still applies.

## Helm

These are alternative fresh-install examples. Build and load/push the current
image first as described in the [README](../README.md), and retain its
`CB_IMAGE_TAG` in the same shell. Use one example for a new release.

Default installation needs no model service. To enable bounded Pod logs, set the Helm installation option `--set features.logs=true`. This adds only `get` on `pods/log`. The application never exposes following or exec; Kubernetes RBAC itself cannot distinguish the `follow` query parameter from other Pod log GET requests. Turning it off removes that permission when the Helm configuration is applied.

For an Ollama service already deployed in namespace `ai`:

```sh
helm install cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --set auth.existingSecret=cluster-brain-auth \
  --set-string image.tag="$CB_IMAGE_TAG" \
  --set features.logs=true --set ai.enabled=true \
  --set ai.model=YOUR_INSTALLED_MODEL \
  --set ai.endpoint=http://ollama.ai.svc.cluster.local:11434 \
  --set-string 'ai.allowedEndpoints[0]=http://ollama.ai.svc.cluster.local:11434' \
  --wait --timeout 3m
```

Do not use `127.0.0.1` to reach a model on the host from a Pod; loopback refers to the Pod itself. This chart does not install Ollama or configure its network access. If NetworkPolicy is enabled, add the needed DNS/model-service egress as well as Kubernetes API egress. If your proxy requires a credential, create an external Secret with key `api-key` and set `ai.credentialsSecret` to its name. Never inline the key in Helm values or command arguments. Changes to Secret-backed environment credentials require a rollout restart.

For OpenRouter, create a Kubernetes Secret named `cluster-brain-openrouter` in the application namespace, with the key in its `api-key` field, using your secret manager. Install without placing the key in Helm values or shell history:

```sh
helm install cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --set auth.existingSecret=cluster-brain-auth \
  --set-string image.tag="$CB_IMAGE_TAG" \
  --set ai.provider=openrouter --set ai.enabled=true \
  --set ai.endpoint=https://openrouter.ai --set ai.model=openrouter/free \
  --set-string 'ai.allowedEndpoints[0]=https://openrouter.ai' \
  --set ai.credentialsSecret=cluster-brain-openrouter \
  --wait --timeout 3m
```

NetworkPolicy deployments also need DNS and HTTPS egress to OpenRouter. The chart does not install a cloud-aware egress policy.

For direct providers, use the same existing-Secret configuration. For example,
with an existing `cluster-brain-openai` Secret containing the `api-key` field:

```sh
helm install cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --set auth.existingSecret=cluster-brain-auth \
  --set-string image.tag="$CB_IMAGE_TAG" \
  --set ai.provider=openai --set ai.enabled=true \
  --set ai.allowPaidModels=true --set ai.model=gpt-5.4-mini \
  --set-string 'ai.allowedEndpoints[0]=https://api.openai.com' \
  --set ai.credentialsSecret=cluster-brain-openai \
  --wait --timeout 3m
```

For DeepSeek, use `ai.provider=deepseek`, `ai.model=deepseek-flash`,
`https://api.deepseek.com` in the allowlist and your DeepSeek credentials Secret.
The endpoint may be omitted to select the provider default. Build/load the new
image before installation; existing Pods do not gain providers from a chart edit.
NetworkPolicy installations must permit DNS and the chosen external HTTPS API.

## Investigate a resource

Open a resource and choose **Investigate**, or select a target on the AI assistant page. Enter a question and approve sharing the sanitized evidence and recent in-memory chat context with the configured endpoint. Log sharing is a separate checkbox, enabled only for Pod targets when the installation allows logs. Changing the target clears previous conversation context. Clear a conversation whenever you no longer need it; it is not persisted to a database and is lost on reload/disconnect.

By default, the platform fixes a single target. To investigate its application context, select **Include confirmed related resources**, review **Investigation scope**, then approve context sharing. The scope contains at most eight resources within three confirmed relationship hops in the same namespace: owner UID relationships, declared Ingress backends and published EndpointSlice Pod references. Selector matches, Namespace hubs and configuration references never expand scope. Cluster-scoped roots remain single-resource investigations. The scope resolver examines at most 5000 candidate objects and 10000 confirmed edges; incomplete/truncated scope is explicit.

The model chooses bounded tool names, never new targets, arbitrary API paths or shell commands. Resource identities/relationships are fingerprinted at preview; changes require **Refresh scope** and renewed consent. Status updates alone do not invalidate the preview. Each tool validates authorization and resource identity again. Approved scope is shown with each answer; evidence targets identify what was collected. Scope approval does not guarantee that every possible tool ran: context and 24-entry evidence limits apply, and omitted/truncated evidence is disclosed. Increase the configured context budget or select a narrower target when needed. Logs from approved Pods require a separate checkbox and installation permission. Changing target or scope clears conversation context and sharing consent.

Invalid model plans fall back to status/events/relationships/rollout evidence. The default `status-first-v1` strategy collects resource statuses before optional tools. Opt-in `priority-v1` orders affected/comparison resources and warning checks before larger output and can re-read status once on version drift within the same UID and budgets. See [retrieval controls and collection records](retrieval.md). Deterministic health findings are also available as a tool. The metrics tool reports current Pod/Node samples when enabled; workload investigations can inspect their approved Pods. Recent changes remain unavailable until a durable history store exists. Single-target rollout evidence includes up to 20 retained owned ReplicaSets; reviewed-scope rollout evidence is restricted to approved ReplicaSets. Neither is a durable timeline.

Inspect each E-number's tool output, collection time and resource version below the answer. **Tool observations** state returned status/warning facts with their exact evidence IDs; they are generated by the platform, separately from **Model interpretation**. Unknown or missing model citations are flagged rather than automatically attached to claims. Valid IDs establish which evidence was supplied, not whether the model interpreted it correctly. Small models may omit citations or reason poorly; the warning and raw evidence remain visible. Answers can be wrong, stale or incomplete. No action was executed.

Investigations have a 120-second deadline, at most two concurrent requests and ten accepted requests per minute per installation. Tool results are bounded; serialized evidence is capped by a computed allowance below 32 KiB, prior history at most six messages of 2000 bytes each, answer output at most 16 KiB. Collection allows at most 23 registry calls and 24 evidence entries including a limit marker. The default model context is **4096 tokens**; Settings or `CB_AI_CONTEXT_TOKENS` / `ai.contextTokens` accepts 2048–16384. History/evidence budgets shrink with the context setting. Larger windows consume more memory and can increase latency; byte counts are not token measurements and model tokenizers differ, so missing/truncated evidence must be treated as uncertainty. The browser retains at most 20 turns before requiring a clear. Cancellation, page navigation, server shutdown and provider configuration changes cancel provider requests. There is no automatic provider retry after partial output; retry explicitly after fixing the cause. If deploying behind a streaming proxy, configure a response/read timeout above 125 seconds.

## Logs and sensitive text

The Pod detail log viewer reads at most 100 lines / 32 KiB from the last hour. The API allows 1–500 lines, always with the same byte/time bounds and a ten-second deadline. It requires an explicit declared container; the AI tool uses the Pod's first regular container and at most 100 lines. A previous-container toggle is available in the viewer. There is no following or raw log persistence.

The server redacts common secret-like assignments, bearer tokens, API key patterns, private-key blocks and known configured credentials. Full raw specs, environment values, Secret data and ConfigMap contents never enter model context. **Redaction is best effort:** arbitrary sensitive prose can remain. Cluster text and model output are untrusted, rendered as escaped text, and cannot change authorization. Do not share data with a model endpoint unless its deployment is appropriate for that data.

## Troubleshooting

- **AI disabled**: enable a configured provider; if `CB_AI_DISABLED=true`, deployment policy must change first.
- **Endpoint rejected**: update the deployment allowlist to the exact trusted origin; do not add URL credentials, `/api` paths or query strings.
- **Model unavailable / 502**: check the saved endpoint is the Ollama API, the model is installed, the host/Pod can reach it, and any proxy credential is correct. Provider error bodies and keys are not reflected to the browser.
- **OpenRouter authentication / quota / model errors**: check the saved key and account permissions, refresh the catalog, and check free-model availability or account limits. No automatic paid fallback is used.
- **Plan timeout**: a cold model may take longer to load; the safe default tool plan is used if planning fails. The overall deadline still applies.
- **Incomplete stream / cancelled**: partial output is not a completed investigation. Retry explicitly; configuration updates also cancel in-flight work.
- **Logs disabled / Forbidden**: enable `features.logs`, verify `get pods/log` RBAC, and select a real Pod/container. Container restarts or missing logs can produce an unavailable result.

Select **Structured answer** to organize model observations, possible causes, uncertainty and next checks. Output appears after validation; malformed output returns an error while keeping collected evidence. Plain streaming remains the default. See [structured answers](structured-answers.md). Reference checks do not establish diagnostic truth, and suggested checks are not executed.

## Gemini and Anthropic

Both providers are available in Settings with server-side API keys, account model
discovery, explicit paid-inference consent and per-investigation data-sharing
consent. Gemini uses its fixed `https://generativelanguage.googleapis.com` origin
(default model `gemini-3.8-flash`); Anthropic uses
`https://api.anthropic.com` (default `claude-haiku-5-5`). Model availability and
charges depend on the provider account. For persistent Helm configuration choose
`ai.provider=gemini` or `anthropic`, set `ai.model`, enable AI and paid inference,
and supply `ai.credentialsSecret`; do not put a key in values files. Explicit origin
allowlists replace defaults and must include the selected provider. See
[provider configuration details](investigations.md#google-gemini).

## Z.ai GLM

Select **Z.ai (GLM)** in Settings, enter a **standard Z.ai API key**, allow paid
inference, enable AI and save. The default model is `glm-5.3`; enter a different
supported text model ID manually if needed. Account model discovery is unavailable
and its button is disabled. No inferred or static catalog is presented as account
access. Model availability, billing and quotas depend on the Z.ai account.

The fixed origin is `https://api.z.ai`; the adapter internally uses the documented
`/api/paas/v4/chat/completions` path through the existing OpenAI Go SDK. Coding Plan
subscription endpoints are not used. Explicit installation allowlists must include
this origin. For persistent Helm configuration use `ai.provider=glm`, `ai.model`,
`ai.enabled=true`, `ai.allowPaidModels=true`, and `ai.credentialsSecret` containing
`api-key`; keep keys out of values files.

GLM-5.3 uses low reasoning effort; documented older hybrid models have thinking
disabled. Reasoning text is never displayed as answer content. Output token limits,
structured-answer validation, consent, cancellation and read-only policies remain
enforced. Reported token usage is retained when supplied; billed cost is unknown.
The integration is tested with mocked streams, not a live account.
See [Z.ai quick start](https://docs.z.ai/guides/overview/quick-start) and
[chat API parameters](https://docs.z.ai/api-reference/llm/chat-completion).
