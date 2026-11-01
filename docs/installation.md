# Installation

Follow the root README for image build, an existing authentication Secret, and a private Helm installation. There are no external services or databases to provision. API groups used by the chart must be enabled; readiness requires every supported kind to complete initial synchronization. The installation watches all namespaces, so size memory limits for your cluster. Start with a disposable cluster and measure informer memory before deploying to a large cluster.

For private registries, set `imagePullSecrets` to existing registry Secret references. Set image tags explicitly; production environments should mirror and pin reviewed image digests. The development Dockerfile pins tool versions but uses mutable base-image tags; image signing/SBOM and digest-pinned release automation are remaining work.

## Authentication and network access

The chart requires `auth.existingSecret` containing key `token`. The process refuses to start without a 32-character token. API requests use a bearer token; the frontend stores it only in memory. Anyone with that credential can inspect the entire inventory. The service-account token is used only server-side, and does not identify browser users.

The chart installs only a ClusterIP service and no ingress. ClusterIP is reachable by other cluster workloads and is not a network isolation mechanism. Authentication remains mandatory. Default NetworkPolicy is **disabled**, because the Kubernetes API endpoint/CNI behavior varies. To enable it, supply both ingress rules for your trusted access path and egress rules for your actual API endpoint and DNS if needed. Empty rules deny traffic. NetworkPolicy requires an enforcing CNI; kind's default CNI is not a security verification environment for it.

Use loopback `kubectl port-forward` for the first release. To share a deployment, place it behind an authenticated TLS gateway, restrict allowed origins and networks, and retain the application token. TLS termination and OIDC are external responsibilities in this release. Never send the bearer token over an untrusted plaintext link. Do not publish the service with an unauthenticated ingress or LoadBalancer.

TLS Secret expiry findings are disabled by default because enabling them grants cluster-wide read access to Secret objects. Opt in with `--set features.tlsCertificateTracking=true` only after reviewing the [permission and data handling details](security/permissions.md). If cert-manager is installed, its Certificate status can be tracked separately with `--set features.certManagerCertificates=true`; this does not enable Secret reads.

## Image builds and token rotation

Build from the current checkout with `make image`. Every invocation creates a new
image tag containing the Git revision and build timestamp, and checks for current
base images. Docker reuses unchanged build layers; changed source files are rebuilt.
To use a known tag throughout the installation commands, set `CB_IMAGE_TAG` and
pass `IMAGE_TAG` as shown in the [README](../README.md). Load that image into kind
or push it to your registry, then pass the matching `image.repository` and
`image.tag` to Helm. Building an image does not replace running Pods.

The installation commands create a new Helm release. For an existing release,
keep its authentication Secret and saved Helm values before deciding how to
replace the deployment; do not rerun the fresh-install commands against it.

The chart uses your existing authentication Secret. To rotate access, replace the
Secret's `token` data and run
`kubectl -n cluster-brain rollout restart deployment/cluster-brain`;
environment credentials change only after Pods restart. Existing sessions must
reconnect with the new token. In-memory inventory and UI-only provider settings
are rebuilt after every restart. Externally managed Secrets have their own lifecycle.

For explicit kind context selection, see the [quick walkthrough](quick-start.md).
Actual verification history is recorded in [testing](testing.md).

## Troubleshooting

- **401**: invalid or missing operator token. Paste the token value, not a base64 representation or the `Bearer` prefix.
- **Not ready / partial inventory**: inspect `/api/v1/status` through an authenticated request and Pod logs. Check the chart's ClusterRoleBinding, API reachability, and list/watch permissions. Cached data can be stale after watch interruptions; initial synchronization is not a continuous connectivity guarantee.
- **CrashLoopBackOff**: verify the authentication Secret exists and its `token` value is at least 32 characters; inspect logs. Configuration errors exit explicitly.
- **ImagePullBackOff**: build/push an image reachable by the cluster, or load it into kind. This project has not published an official image.
- **Empty graph**: select the correct namespace and check whether related objects are cached. The graph cannot prove traffic, external services, CRD dependencies or missing reference targets.
- **Resource not found**: the object may have been deleted or the informers have not synchronized. Only supported resource kinds are exposed.
- **No metrics**: enable `features.metrics=true`, verify a compatible Metrics API is installed and the ServiceAccount can list `nodes.metrics.k8s.io` / `pods.metrics.k8s.io`. **No history**: durable history is not implemented. **AI or logs disabled**: enable and configure the optional features as described in [AI setup](ai.md); defaults intentionally require no provider/log permissions.

Uninstall with `helm uninstall cluster-brain -n cluster-brain`. The externally managed auth Secret and namespace remain. Delete only the test namespace/cluster you created when cleaning up a disposable environment.

## Optional resource metrics

Install a compatible Metrics Server separately, then set the Helm installation option `--set features.metrics=true`. This grants only `list` on `pods` and `nodes` in `metrics.k8s.io`; the default chart grants neither. For local development use `CB_METRICS_ENABLED=true`.

The dashboard and resource details show current CPU (millicores), memory working set (MiB), sample timestamp/window, Pod requests/limits and Node allocatable resources. Missing configuration is shown as not set, not zero. Pod totals use Kubernetes' resource helpers, including init-container and Pod-level resource rules; mixed unlimited-container limits are not displayed as a finite Pod cap. Per-container usage/configuration is available in details. Requests describe configured specifications, not necessarily current allocations during an in-place resize.

Collection uses bounded five-second requests every 30 seconds, independently of inventory and API requests. A missing API, denied permission or invalid response clears that kind's cached samples and leaves the dashboard usable. Samples older than two minutes are marked stale. At most 5000 samples per kind are cached; truncation is explicit in API availability metadata. The UI shows up to 50 samples; use namespace filters or resource details for larger inventories. Metrics API support currently targets `metrics.k8s.io/v1beta1`. This is current resource inspection, not historical monitoring; see [Kubernetes' metrics pipeline](https://kubernetes.io/docs/tasks/debug/debug-cluster/resource-metrics-pipeline/).

## Telegram and Microsoft Teams notifications

### Custom webhooks and Signal

Enable either channel in **Settings → Notifications**, enter its connection, save,
and send a test. Custom webhooks receive POST JSON:

```json
{"schemaVersion":"v1","source":"cluster-brain","message":"Cluster Brain health findings ..."}
```

An optional bearer token sets `Authorization: Bearer ...`. A 2xx response means the
receiver accepted the request. One custom webhook destination is supported per installation.
Public HTTPS receivers on port 443 work without extra allowances.

Signal requires a separately managed [signal-cli-rest-api bridge](https://github.com/bbernhard/signal-cli-rest-api).
Register or link a sender using the bridge's own setup instructions, then enter
its complete `/v2/send` URL, E.164 sender number, and up to ten recipient phone
numbers or `group.` IDs. The optional bearer token is for an authenticated proxy
in front of the bridge. Cluster Brain does not register accounts or run the bridge.
Prefer a persistent bridge mode such as `json-rpc` for the five-second delivery deadline.
Signal sender and recipients are write-only; blank fields preserve saved values.
Clear the saved connection to remove its existing token or numbers.

Private receivers need both an exact allowed origin and its resolved IP range:

```yaml
notifications:
  enabled: true
  shareMetadata: true
  signalEnabled: true
  customEnabled: false
  credentialsSecret: cluster-brain-notifications
  allowedOrigins:
    - http://signal-api.notifications.svc:8080
  privateCIDRs:
    - 10.96.0.0/12 # Example only: use your receiver's actual Service/network range.
```

Origins contain only scheme, host and optional port. All resolved addresses must
be public or explicitly permitted private addresses; only listed origins may use
private ranges or HTTP/nonstandard ports. Loopback and link-local addresses stay
blocked even with broad CIDR entries. Prefer HTTPS when supported. Restrict bridge
network access to Cluster Brain; plaintext HTTP transmits message data and bearer
tokens without transport encryption. Proxy environment variables and redirects
are not used for notification delivery.

The credentials Secret can contain `custom-webhook-url`, `custom-webhook-token`,
`signal-webhook-url`, `signal-webhook-token`, `signal-number`, and
`signal-recipients` (comma separated). These keys are optional; provide the ones
needed by enabled channels. Keep endpoint paths/query credentials in the Secret,
not `allowedOrigins`. Direct deployments use `CB_CUSTOM_ENABLED`,
`CB_CUSTOM_WEBHOOK_URL`, `CB_CUSTOM_WEBHOOK_TOKEN`, `CB_SIGNAL_ENABLED`,
`CB_SIGNAL_WEBHOOK_URL`, `CB_SIGNAL_WEBHOOK_TOKEN`, `CB_SIGNAL_NUMBER`, and
`CB_SIGNAL_RECIPIENTS`. Network allowances use comma-separated
`CB_NOTIFICATIONS_ALLOWED_ORIGINS` and `CB_NOTIFICATIONS_PRIVATE_CIDRS`.
The existing channel filters and rate limits apply.


Slack and Discord are also supported. In **Settings → Notifications**, enable the channel,
paste its incoming webhook URL, save, and send a test. For Slack, create an app,
enable Incoming Webhooks, and add one to your channel (`hooks.slack.com/services/...`).
For Discord, create a webhook in the channel's **Integrations → Webhooks** settings
(`discord.com/api/webhooks/...`). Webhook URLs are credentials and are never returned by the API.
Slack messages use plain text blocks; Discord mentions and embeds are suppressed.

To preserve these channels across restarts, set Helm `notifications.slackEnabled`
and/or `notifications.discordEnabled` and put the URLs in the configured credentials
Secret under `slack-webhook-url` and `discord-webhook-url`. Direct server deployments
can use `CB_SLACK_ENABLED`, `CB_SLACK_WEBHOOK_URL`, `CB_DISCORD_ENABLED`, and
`CB_DISCORD_WEBHOOK_URL`. The global notification and metadata-sharing settings
must also be enabled. Severity, namespace, repeat, and delivery limits apply to all channels.


Open **Settings → Notifications** to enable a channel, enter its credentials,
choose namespace/severity filters, approve metadata sharing, save, and send a test.
Telegram needs a bot token from BotFather and a numeric chat ID (or `@channel`).
The recipient must start the bot or grant it permission to post in the group/channel.
No subscription commands or Telegram inbound webhook are installed.

For Teams, use the Workflows app to create a **When a Teams webhook request is
received** trigger configured for **Anyone**, followed by an action that posts the
received Adaptive Card to your destination. Assign a co-owner so the workflow is
not tied to one employee's account. Use the signed webhook URL as the credential.
Only HTTPS Workflows URLs on `*.environment.api.powerplatform.com` and
`*.logic.azure.com` are supported. Legacy connector URLs and OAuth-authenticated
workflows are not supported. Tenant policy may prevent the required authentication
mode. See [Microsoft's Workflows instructions](https://learn.microsoft.com/en-us/microsoftteams/platform/webhooks-and-connectors/how-to/add-incoming-webhook)
and [Telegram's sendMessage contract](https://core.telegram.org/bots/api#sendmessage).

Settings entered in the UI are in memory. To preserve them, provision an external
Kubernetes Secret with `telegram-bot-token`, `teams-webhook-url`, `slack-webhook-url`, and/or `discord-webhook-url` keys through
your secret manager. Set these Helm installation values (never put credentials in
values or command arguments):

```yaml
notifications:
  enabled: true
  shareMetadata: true
  telegramEnabled: true
  teamsEnabled: false
  chatId: '-1001234567890' # Replace with your actual destination.
  minimumSeverity: critical
  namespaces: [] # All namespaces, or a list of up to 20 names.
  repeatMinutes: 60
  credentialsSecret: cluster-brain-notifications
```

For source-based operation, the equivalent variables are
`CB_NOTIFICATIONS_ENABLED`, `CB_NOTIFICATIONS_SHARE_METADATA`,
`CB_TELEGRAM_ENABLED`, `CB_TEAMS_ENABLED`, `CB_TELEGRAM_CHAT_ID`,
`CB_NOTIFICATIONS_MINIMUM_SEVERITY`, `CB_NOTIFICATIONS_REPEAT_MINUTES`, and
`CB_NOTIFICATIONS_NAMESPACES` (comma-separated). Supply secrets through
`CB_TELEGRAM_BOT_TOKEN` and `CB_TEAMS_WEBHOOK_URL`. Environment/Secret changes
require a process restart. When NetworkPolicy is enabled, permit DNS and HTTPS
egress to the chosen services; the chart does not configure service-aware egress.
Ambient HTTP proxies and private-network destinations are intentionally unsupported.

Digests contain finding codes and resource identities, excluding logs, event
messages, Secret contents and AI output. Notifications work without AI. Delivery
starts after synchronized inventory is available; historical watch warnings
suppress automatic sends. The first scan includes existing eligible findings.
Repeat suppression, status and pending work are in memory; settings edits and
restarts can repeat alerts, and outages can lose notifications. There is no
recovery notification, durable queue or individual subscription. Tests use the
saved configuration and the same per-channel 30-second limit. A successful test
means HTTP acceptance, not confirmed delivery to a person. See the
[API and delivery bounds](api.md#notifications).
