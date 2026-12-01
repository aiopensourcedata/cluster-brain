# Cluster Brain

A self-hosted Kubernetes dashboard with resource inventory, health findings, optional resource metrics, topology, and optional Ollama, local OpenAI-compatible, OpenRouter, OpenAI GPT, DeepSeek, Google Gemini, Anthropic Claude or Z.ai GLM investigations with reviewed related-resource scopes.

- Browse nodes, namespaces, workloads, services, ingresses, and events.
- Inspect resource conditions, containers, and bounded Pod logs.
- Explore relationships from ownership, selectors, EndpointSlices, and references.
- Investigate a selected resource with read-only tools and cited evidence.
- Receive opt-in health-finding notifications through Telegram, Microsoft Teams Workflows, Slack, Discord, custom webhooks, or a self-hosted Signal bridge.
- Capture investigations with the CLI and inspect evidence age, identity changes, and citation references offline.

Light and dark themes follow your initial system preference and can be changed from the header. Tokens are verified before the workspace opens. The sidebar collapses to an icon rail on desktop and opens as a drawer on mobile. Settings groups AI providers, notifications and installation details into separate tabs.

Kubernetes access is read-only. AI, logs and notifications are disabled by default. The dashboard needs neither a model provider nor a database.

## How it works

The server, not the model, owns Kubernetes access. The model may only suggest registered tool names; Cluster Brain fixes the target, scope, authorization, call budget, and evidence byte budget.

```mermaid
flowchart LR
    operator[Operator] --> ui[Cluster Brain web UI]
    ui --> api[Go API]
    api --> auth{Authenticated operator?}
    auth -->|No| deny[Reject request]
    auth -->|Yes| scope[Server builds bounded evidence scope]
    scope --> consent{Operator approves related resources?}
    consent -->|No| stop[No investigation]
    consent -->|Yes| plan[Server plans bounded read-only tool calls]
    plan --> tools[UID-pinned read-only tool registry]
    tools --> k8s[Kubernetes API]
    k8s --> evidence[Evidence with provenance, limits, and omissions]
    evidence --> provider[Optional AI provider]
    provider --> answer[Structured diagnosis]
    answer --> validate{Evidence references valid?}
    validate -->|No| reject[Reject answer]
    validate -->|Yes| display[Show cited answer in UI]
    evidence --> capture[CLI capture]
    capture --> offline[Offline report and blinded claim review]
```

## Install

Requires Git, Make, Docker, Helm, kubectl, OpenSSL, and a Kubernetes cluster. Tested with Kubernetes 1.34. Build the image locally; no registry image is published yet.

```sh
git clone https://github.com/aiopensourcedata/cluster-brain.git
cd cluster-brain
CB_IMAGE_TAG="$(git rev-parse --short HEAD)-$(date -u +%Y%m%d%H%M%S)"
make image IMAGE_TAG="$CB_IMAGE_TAG"

# For kind; otherwise push the image to a registry your cluster can reach.
kind load docker-image "cluster-brain:$CB_IMAGE_TAG" --name YOUR_CLUSTER

kubectl create namespace cluster-brain
umask 077
openssl rand -hex 32 > /tmp/cluster-brain-token
kubectl -n cluster-brain create secret generic cluster-brain-auth \
  --from-file=token=/tmp/cluster-brain-token
helm install cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --set auth.existingSecret=cluster-brain-auth \
  --set-string image.tag="$CB_IMAGE_TAG" \
  --wait --timeout 3m
kubectl -n cluster-brain port-forward service/cluster-brain 8081:80
```

Open **http://127.0.0.1:8081** and enter the token. Save it securely and remove the temporary file. All token holders have cluster-wide read access and provider administration; namespace filters do not restrict permissions. Keep the service private.

Builds use the current checkout and a unique image tag. Run `git pull --ff-only`
before building when you want the latest remote changes. No registry image is
published. For a registry-backed cluster, push the built image and set
`image.repository` and `image.tag` to match.

Provider settings entered only through the UI are held in memory and must be
configured again after a restart. See the [quick walkthrough](docs/quick-start.md)
for kind installation and incident checks.

## Documentation

- [Installation](docs/installation.md)
- [Local development](docs/development.md) and [testing](docs/testing.md)
- [AI provider and log configuration](docs/ai.md)
- [Notification setup](docs/installation.md#telegram-and-microsoft-teams-notifications)
- [Evidence capture and offline inspection](docs/investigations.md)
- [Budgeted evidence retrieval](docs/retrieval.md)
- [Structured investigation answers](docs/structured-answers.md)
- [Disposable incident checks](docs/scenarios.md)
- [Diagnose saved snapshots (source-built CLI)](docs/snapshot-diagnosis.md)
- [Offline reports and claim review](docs/evaluation.md)
- [Evaluation cases and reviewer tooling](evaluation/README.md)
- [Scenario coverage target](docs/architecture/scenario-coverage.md)
- [Run and resume a planned snapshot batch](docs/batch-runner.md)
- [Structured-output contract checks](docs/structured-output.md)
- [Reliable investigation roadmap](docs/architecture/investigation-roadmap.md)
- [API](docs/api.md) and [architecture](docs/architecture/overview.md)
- [Project comparison](docs/architecture/competitive-analysis.md)
- [Security](docs/security/threat-model.md) and [permissions](docs/security/permissions.md)
- [Known limitations](docs/limitations.md)
- [Contributing](CONTRIBUTING.md), [security policy](SECURITY.md) and
  [code of conduct](CODE_OF_CONDUCT.md)

## Project scope

Cluster Brain is an open-source, self-hosted project. The dashboard never writes
to Kubernetes. The separate scenario and investigation CLIs are opt-in
evaluation tools, require explicit cluster context and mutation flags, and keep
their artifacts local and private.

The repository contains product documentation, unit/integration tests and the
public evaluation cases under [`evaluation/`](evaluation/README.md). Private
operational artifacts, credentials and retained cluster evidence are not part of
the public source tree.

Licensed under [Apache-2.0](LICENSE). Dependency notices are preserved in
[THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
