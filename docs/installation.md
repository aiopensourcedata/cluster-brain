# Installation and upgrades

Follow the root README for image build, an existing authentication Secret, and a private Helm installation. There are no external services or databases to provision. API groups used by the chart must be enabled; readiness requires every supported kind to complete initial synchronization. The installation watches all namespaces, so size memory limits for your cluster. Start with a disposable cluster and measure informer memory before deploying to a large cluster.

For private registries, set `imagePullSecrets` to existing registry Secret references. Set image tags explicitly; production environments should mirror and pin reviewed image digests. The development Dockerfile pins tool versions but uses mutable base-image tags; image signing/SBOM and digest-pinned release automation are remaining work.

## Authentication and network access

The chart requires `auth.existingSecret` containing key `token`. The process refuses to start without a 32-character token. API requests use a bearer token; the frontend stores it only in memory. Anyone with that credential can inspect the entire inventory. The service-account token is used only server-side, and does not identify browser users.

The chart installs only a ClusterIP service and no ingress. ClusterIP is reachable by other cluster workloads and is not a network isolation mechanism. Authentication remains mandatory. Default NetworkPolicy is **disabled**, because the Kubernetes API endpoint/CNI behavior varies. To enable it, supply both ingress rules for your trusted access path and egress rules for your actual API endpoint and DNS if needed. Empty rules deny traffic. NetworkPolicy requires an enforcing CNI; kind's default CNI is not a security verification environment for it.

Use loopback `kubectl port-forward` for the first release. To share a deployment, place it behind an authenticated TLS gateway, restrict allowed origins and networks, and retain the application token. TLS termination and OIDC are external responsibilities in this release. Never send the bearer token over an untrusted plaintext link. Do not publish the service with an unauthenticated ingress or LoadBalancer.

TLS Secret expiry findings are disabled by default because enabling them grants cluster-wide read access to Secret objects. Opt in with `--set features.tlsCertificateTracking=true` only after reviewing the [permission and data handling details](security/permissions.md). If cert-manager is installed, its Certificate status can be tracked separately with `--set features.certManagerCertificates=true`; this does not enable Secret reads.

## Upgrades and token rotation

```sh
helm upgrade cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --reset-then-reuse-values \
  --set image.repository=YOUR_REGISTRY/cluster-brain --set image.tag=0.5.0 \
  --wait --timeout 3m
```

Build and load/push the new image before upgrading. Version 0.5.0 adds direct GPT/DeepSeek providers and saved-snapshot diagnosis, alongside evidence capture, freshness checks, budgeted retrieval and structured answers. The separate scenario runner is built from source. Existing 0.4.0 and earlier images do not contain the new direct providers. Build the new image and change the deployed tag to replace the running Pods. `--reset-then-reuse-values` merges the new chart defaults with your saved release settings and explicit overrides; check `helm upgrade --help` if your Helm installation does not recognize this flag.

Keep the same existing Secret to preserve access; chart upgrades never generate a new token. To rotate, replace the Secret's `token` data and run `kubectl -n cluster-brain rollout restart deployment/cluster-brain`; environment credentials change only after Pods restart. Existing sessions must reconnect with the new token. In-memory inventory is rebuilt after every restart. Helm rollback can restore manifests but cannot restore the old contents of an externally managed Secret.

The 0.5.0 image build and disconnected startup/authentication/shutdown checks
passed for disabled AI, OpenAI and DeepSeek profiles using synthetic keys. Live
GPT/DeepSeek inference and a live 0.5.0 cluster upgrade have not been tested.
The earlier 0.4.0 image checks also passed. The deployed 0.4.0 image was subsequently observed with 1/1 ready replicas; full UI/provider regression checks were not repeated. For a short sequence
with explicit kind context selection, see the [quick walkthrough](quick-start.md).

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

Install a compatible Metrics Server separately, then upgrade with `--set features.metrics=true`. This grants only `list` on `pods` and `nodes` in `metrics.k8s.io`; the default chart grants neither. For local development use `CB_METRICS_ENABLED=true`.

The dashboard and resource details show current CPU (millicores), memory working set (MiB), sample timestamp/window, Pod requests/limits and Node allocatable resources. Missing configuration is shown as not set, not zero. Pod totals use Kubernetes' resource helpers, including init-container and Pod-level resource rules; mixed unlimited-container limits are not displayed as a finite Pod cap. Per-container usage/configuration is available in details. Requests describe configured specifications, not necessarily current allocations during an in-place resize.

Collection uses bounded five-second requests every 30 seconds, independently of inventory and API requests. A missing API, denied permission or invalid response clears that kind's cached samples and leaves the dashboard usable. Samples older than two minutes are marked stale. At most 5000 samples per kind are cached; truncation is explicit in API availability metadata. The UI shows up to 50 samples; use namespace filters or resource details for larger inventories. Metrics API support currently targets `metrics.k8s.io/v1beta1`. This is current resource inspection, not historical monitoring; see [Kubernetes' metrics pipeline](https://kubernetes.io/docs/tasks/debug/debug-cluster/resource-metrics-pipeline/).
