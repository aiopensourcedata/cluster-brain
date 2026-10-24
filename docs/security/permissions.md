# Required Kubernetes permissions

The chart grants only `get`, `list`, `watch` on:

| API group | Resources |
|---|---|
| core | nodes, namespaces, pods, services, events |
| apps | deployments, replicasets, statefulsets, daemonsets |
| batch | jobs, cronjobs |
| networking.k8s.io | ingresses |
| discovery.k8s.io | endpointslices |

There are no wildcard resources or verbs. Secrets and ConfigMaps are not readable by the service account. Kubernetes naturally grants some discovery/self-review permissions to authenticated service accounts; this chart does not add them. The authentication Secret is delivered by kubelet as an environment variable, not fetched by the application client. Pod spec references can reveal Secret/ConfigMap **names**, which are topology reference nodes only.

ClusterRole is required because this initial installation watches all namespaces and cluster-scoped Nodes/Namespaces. Namespace-limited watches and Role-only installation are future work. The browser operator token is separately verified by the backend and grants read access to this installation; it is not forwarded to Kubernetes.

Use `kubectl auth can-i` with `--as=system:serviceaccount:cluster-brain:cluster-brain` in a disposable cluster to check intended permissions. Verify at least `list pods --all-namespaces` succeeds while `get secrets`, `get pods/log`, `create pods/exec`, `delete pods` and `patch deployments.apps` fail. The installation smoke test also performs real forbidden Kubernetes requests as the service account, rather than relying only on chart inspection.
