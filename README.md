# Cluster Brain

An open-source, self-hosted, read-only Kubernetes intelligence dashboard. The first release focuses on trustworthy cluster inventory and relationship evidence. It works without an AI provider, database, or observability system.

## Available now

- Go API and React/TypeScript UI in one container, with token authentication.
- client-go informer inventory for Nodes, Namespaces, Pods, Deployments, ReplicaSets, StatefulSets, DaemonSets, Services, Ingresses, Jobs, CronJobs, EndpointSlices and core Events.
- Overview counts and health, namespace/kind/status/name filters, pagination, sanitized resource details, conditions, container images and recent events.
- Interactive topology with UID-verified owners, namespace membership, Ingress service references, EndpointSlice Pod references, inferred Service selectors and name-only ConfigMap/Secret references.
- Read-only Helm installation with resource limits, probes, a non-root container and optional configurable NetworkPolicy.

AI, provider configuration, logs, metrics, durable history, arbitrary resource YAML, multi-user/OIDC authorization and cluster writes are **not implemented**. The corresponding UI states say so. No fake cluster data is used. See [limitations and roadmap](docs/limitations.md).

## Quick start

Requirements: Docker, Helm, kubectl, and a Kubernetes cluster (chart permits 1.30+; see [verification](docs/verification.md) for actually tested versions). There is no published image yet; build it yourself.

```sh
git clone https://github.com/aiopensourcedata/cluster-brain.git
cd cluster-brain
docker build -t cluster-brain:0.1.0 .
# For kind only:
kind load docker-image cluster-brain:0.1.0 --name YOUR_CLUSTER

kubectl create namespace cluster-brain
umask 077
openssl rand -hex 32 > /tmp/cluster-brain-token
kubectl -n cluster-brain create secret generic cluster-brain-auth \
  --from-file=token=/tmp/cluster-brain-token
helm upgrade --install cluster-brain deploy/helm/cluster-brain \
  --namespace cluster-brain --set auth.existingSecret=cluster-brain-auth \
  --wait --timeout 3m
kubectl -n cluster-brain port-forward service/cluster-brain 8081:80
```

Open `http://127.0.0.1:8081` and enter the token from `/tmp/cluster-brain-token`. The token stays in the tab's memory; reconnect after reloading. The generated file includes a trailing newline; the server trims surrounding whitespace when loading its token. Remove your temporary token file when you have saved it securely. For a non-kind cluster, push the image to a reachable registry and set `image.repository` and `image.tag`.

All token holders can read cluster-wide operational inventory. A namespace selector is a filter, not an authorization boundary. Keep the service private and read the [threat model](docs/security/threat-model.md) before shared deployment.

## Development and documentation

- [Local development](docs/development.md)
- [Installation, upgrades and troubleshooting](docs/installation.md)
- [API contract](docs/api.md)
- [Architecture](docs/architecture/overview.md), [upstream evaluation](docs/architecture/competitive-analysis.md), [implementation plan](docs/architecture/implementation-plan.md)
- [Permissions](docs/security/permissions.md), [threat model](docs/security/threat-model.md)
- [Contribution guide](CONTRIBUTING.md)
- [GitHub setup and pushing changes](docs/github.md)

Licensed under Apache-2.0. This is an early foundation, not a production-ready multi-user control plane.
