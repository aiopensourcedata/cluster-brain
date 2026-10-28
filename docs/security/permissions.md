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
| cert-manager.io (opt-in) | certificates |

Core read access also includes `resourcequotas` and `limitranges` for quota and
container-constraint findings. All these inventory resources receive only
`get`, `list`, and `watch`; no policy or quota mutation is permitted.

There are no wildcard resources or verbs. By default Secrets and ConfigMaps are not readable by the service account. Kubernetes naturally grants some discovery/self-review permissions to authenticated service accounts; this chart does not add them. The authentication Secret is delivered by kubelet as an environment variable, not fetched by the application client. Pod spec references can reveal Secret/ConfigMap **names**, which are topology reference nodes only.

Certificate expiry tracking is opt-in with `--set features.tlsCertificateTracking=true`. It grants `get`, `list`, and `watch` on Secrets because Kubernetes RBAC cannot restrict access to certificate fields. The API server necessarily transmits the complete Secret to the process; the informer transform removes Secret data, labels, and annotations before objects enter its cache. Cluster Brain parses only the first PEM certificate in `data.tls.crt` and retains resource identity and certificate validity metadata. It does not parse, retain, log, or return `tls.key`. Leave this feature disabled if that access is outside your trust boundary.

cert-manager status tracking is a separate opt-in with `--set features.certManagerCertificates=true`. It grants `get`, `list`, and `watch` only on `certificates.cert-manager.io`. Cluster Brain enables the informer only when the `certificates.cert-manager.io` CRD is established at startup. Its transform drops the Certificate spec, annotations, and condition messages before caching; only identity, Ready status/reason, and `status.notAfter` are retained. This feature does not grant Secret access. Restart Cluster Brain after installing cert-manager if its CRD was absent at startup.

When `features.logs=true`, one additional rule grants only `get` on core `pods/log`. The application fixes the path and enforces Pod/container validation, 1–500 lines, 32 KiB, last-hour window, ten-second deadline and redaction. It does not grant list/watch on logs, exec, or any write. With default values the Pod log endpoint returns 403 and the service account has no log permission. Provider credentials, when configured through `ai.credentialsSecret`, are also delivered as environment values by kubelet rather than read by the application client.

ClusterRole is required because this initial installation watches all namespaces and cluster-scoped Nodes/Namespaces. Namespace-limited watches and Role-only installation are future work. The browser operator token is separately verified by the backend and grants read access to this installation; it is not forwarded to Kubernetes.

Use `kubectl auth can-i` with `--as=system:serviceaccount:cluster-brain:cluster-brain` in a disposable cluster. Verify `list pods --all-namespaces` succeeds while `get secrets`, `create pods --subresource=exec`, `delete pods` and `patch deployments.apps` fail. Use **`get pods --subresource=log`**, not the ambiguous `get pods/log` syntax, to verify optional log permissions. The baseline installation smoke test also performs real forbidden Secret and log requests when features.logs is off.
