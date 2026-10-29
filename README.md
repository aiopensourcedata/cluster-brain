# Cluster Brain

A self-hosted Kubernetes dashboard with resource inventory, health findings, optional resource metrics, topology, and optional Ollama, OpenRouter, OpenAI GPT, DeepSeek, Google Gemini, Anthropic Claude or Z.ai GLM investigations with reviewed related-resource scopes.

- Browse nodes, namespaces, workloads, services, ingresses, and events.
- Inspect resource conditions, containers, and bounded Pod logs.
- Explore relationships from ownership, selectors, EndpointSlices, and references.
- Investigate a selected resource with read-only tools and cited evidence.
- Capture investigations with the CLI and inspect evidence age, identity changes, and citation references offline.

Light and dark themes follow your initial system preference and can be changed from the header. Tokens are verified before the workspace opens.

Kubernetes access is read-only. AI and logs are disabled by default. The dashboard needs neither a model provider nor a database.

## Install

Requires Docker, Helm, kubectl, and a Kubernetes cluster. Tested with Kubernetes 1.34. Build the image locally; no registry image is published yet.

```sh
git clone https://github.com/aiopensourcedata/cluster-brain.git
cd cluster-brain
docker build -t cluster-brain:0.5.0 .

# For kind; otherwise push the image to a registry your cluster can reach.
kind load docker-image cluster-brain:0.5.0 --name YOUR_CLUSTER

kubectl create namespace cluster-brain
umask 077
openssl rand -hex 32 > /tmp/cluster-brain-token
kubectl -n cluster-brain create secret generic cluster-brain-auth \
  --from-file=token=/tmp/cluster-brain-token
helm upgrade --install cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --set auth.existingSecret=cluster-brain-auth \
  --wait --timeout 3m
kubectl -n cluster-brain port-forward service/cluster-brain 8081:80
```

Open **http://127.0.0.1:8081** and enter the token. Save it securely and remove the temporary file. All token holders have cluster-wide read access and provider administration; namespace filters do not restrict permissions. Keep the service private.

## Upgrade to 0.5.0

Earlier images do not contain these changes. Build a new image from the latest code and upgrade the deployment; changing a tag alone does not rebuild an image. No registry image is published yet.

Version 0.5.0 adds direct OpenAI GPT and DeepSeek providers, explicit paid-inference
consent, and saved-snapshot diagnosis. It also includes evidence capture, freshness
checks, budgeted retrieval and structured answers. The scenario runner is a
separate developer command. Keep your existing authentication Secret when upgrading.

```sh
git pull --ff-only
docker build -t cluster-brain:0.5.0 .
kind load docker-image cluster-brain:0.5.0 --name YOUR_CLUSTER
helm upgrade cluster-brain deploy/helm/cluster-brain \
  -n cluster-brain --reset-then-reuse-values \
  --set image.tag=0.5.0 --wait --timeout 3m
```

For other clusters, push the image to your registry and set `image.repository` accordingly. The upgrade preserves existing settings while merging new chart defaults. If your release explicitly pins `ai.endpoint` or `ai.allowedEndpoints`, include the selected provider origin before using a cloud provider. Optional metrics require `--set features.metrics=true` and an installed compatible Metrics API. See [installation and upgrades](docs/installation.md).

Restart your port-forward after the Pods change. Provider settings entered only
through the UI are held in memory and must be configured again after a restart.

For step-by-step kind upgrades and the next incident checks, see the
[quick walkthrough](docs/quick-start.md).

## Documentation

- [Installation and upgrades](docs/installation.md)
- [Local development](docs/development.md) and [testing](docs/testing.md)
- [AI provider and log configuration](docs/ai.md)
- [Evidence capture and offline inspection](docs/investigations.md)
- [Budgeted evidence retrieval](docs/retrieval.md)
- [Structured investigation answers](docs/structured-answers.md)
- [Disposable incident checks](docs/scenarios.md)
- [Diagnose saved snapshots (source-built CLI)](docs/snapshot-diagnosis.md)
- [Offline reports and claim review](docs/evaluation.md)
- [Fixed case manifests and planned model invocations](docs/experiments.md)
- [Run and resume a planned snapshot batch](docs/batch-runner.md)
- [Structured-output contract checks](docs/structured-output.md)
- [Reliable investigation roadmap](docs/architecture/investigation-roadmap.md)
- [API](docs/api.md) and [architecture](docs/architecture/overview.md)
- [Project comparison](docs/architecture/competitive-analysis.md)
- [Security](docs/security/threat-model.md) and [permissions](docs/security/permissions.md)
- [Known limitations](docs/limitations.md) and [contributing](CONTRIBUTING.md)

Licensed under [Apache-2.0](LICENSE).
