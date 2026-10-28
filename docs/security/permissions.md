# Required Kubernetes permissions

The chart grants only `get`, `list`, `watch` on:

| API group | Resources |
|---|---|
| core | nodes, namespaces, pods, services, events, persistentvolumeclaims, persistentvolumes |
| apps | deployments, replicasets, statefulsets, daemonsets |
| batch | jobs, cronjobs |
| policy | poddisruptionbudgets |
| networking.k8s.io | ingresses, networkpolicies |
| discovery.k8s.io | endpointslices |
| storage.k8s.io | storageclasses, volumeattachments |
| apiextensions.k8s.io | customresourcedefinitions |

Core read access also includes `resourcequotas` and `limitranges` for quota and
container-constraint findings. All these inventory resources receive only
`get`, `list`, and `watch`; no policy or quota mutation is permitted.

There are no wildcard resources or verbs. Secrets and ConfigMaps are not readable by the service account. Kubernetes naturally grants some discovery/self-review permissions to authenticated service accounts; this chart does not add them. The authentication Secret is delivered by kubelet as an environment variable, not fetched by the application client. Pod spec references can reveal Secret/ConfigMap **names**, which are topology reference nodes only.

When `features.logs=true`, one additional rule grants only `get` on core `pods/log`. The application fixes the path and enforces Pod/container validation, 1–500 lines, 32 KiB, last-hour window, ten-second deadline and redaction. It does not grant list/watch on logs, exec, or any write. With default values the Pod log endpoint returns 403 and the service account has no log permission. Provider credentials, when configured through `ai.credentialsSecret`, are also delivered as environment values by kubelet rather than read by the application client.

ClusterRole is required because this initial installation watches all namespaces and cluster-scoped Nodes/Namespaces. Namespace-limited watches and Role-only installation are future work. The browser operator token is separately verified by the backend and grants read access to this installation; it is not forwarded to Kubernetes.

Use `kubectl auth can-i` with `--as=system:serviceaccount:cluster-brain:cluster-brain` in a disposable cluster. Verify `list pods --all-namespaces` succeeds while `get secrets`, `create pods --subresource=exec`, `delete pods` and `patch deployments.apps` fail. Use **`get pods --subresource=log`**, not the ambiguous `get pods/log` syntax, to verify optional log permissions. The baseline installation smoke test also performs real forbidden Secret and log requests when features.logs is off.
