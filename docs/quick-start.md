# Update and run the next checks

## 1. Get the latest code

From your existing checkout:

```sh
git pull --ff-only
```

Stop if this reports local changes or diverged history. Preserve your work before
resolving it; do not reset the checkout blindly. Recent history was rewritten at
the project's request, so an older checkout may need reconciliation.

## 2. Build the current dashboard image

```sh
docker build -t cluster-brain:0.5.0 .
```

The README/chart now use 0.5.0. A 0.4.0 or earlier image does not acquire the new providers by changing
its tag. Build from the updated checkout. No registry image is published.

## 3. Upgrade your existing kind installation

Find the cluster containing your Cluster Brain installation:

```sh
kind get clusters
kubectl config get-contexts
```

Replace `YOUR_CLUSTER` below with that kind cluster name. This upgrade is separate
from the disposable incident-test cluster created later.

```sh
CB_CLUSTER=YOUR_CLUSTER
CB_CONTEXT="kind-$CB_CLUSTER"

kubectl --context "$CB_CONTEXT" get deployment cluster-brain -n cluster-brain
kind load docker-image cluster-brain:0.5.0 --name "$CB_CLUSTER"
helm upgrade cluster-brain deploy/helm/cluster-brain \
  --kube-context "$CB_CONTEXT" -n cluster-brain \
  --reset-then-reuse-values --set image.tag=0.5.0 \
  --wait --timeout 3m
kubectl --context "$CB_CONTEXT" -n cluster-brain \
  get deployment cluster-brain -o jsonpath='{.spec.template.spec.containers[0].image}'
```

The final command should show `cluster-brain:0.5.0` unless you use a custom
repository. For custom release/namespace names, substitute them consistently.
For registry-backed installations, push your built image and use the matching
repository/tag as described in [installation](installation.md).

## 4. Open the updated UI

Stop the old port-forward with Ctrl-C, then start a new one:

```sh
kubectl --context "$CB_CONTEXT" -n cluster-brain \
  port-forward service/cluster-brain 8081:80
```

Open **http://127.0.0.1:8081** with your existing operator token. The assistant now
has a **Structured answer** option. Provider settings saved only in the UI are
in memory: reconfigure them after restart. Environment/Secret-backed defaults
continue to apply. Host port 8080 is not used by these dashboard instructions.

## 5. Prepare the separate test cluster

On the Linux Docker host, inspect the inotify limits:

```sh
sysctl fs.inotify.max_user_instances fs.inotify.max_user_watches
```

An earlier test-node boot failed while allocating an inotify object. On this host
the values were 128 instances and 65536 watches. If they are still below these
values, kind documents this temporary host adjustment:

```sh
sudo sysctl -w fs.inotify.max_user_instances=512
sudo sysctl -w fs.inotify.max_user_watches=524288
```

These are host-wide changes until reboot; they raise limits and do not restart
Docker or stop clusters. Keep any already-higher settings. See
[kind's troubleshooting guide](https://kind.sigs.k8s.io/docs/user/known-issues/#pod-errors-due-to-too-many-open-files).
The next test cluster booted successfully after the operator raised these limits.
The runner does not apply host changes itself.

## 6. Run the incident checks

Use a terminal with Go 1.26.10+ available on PATH. The API image is separate from
the fixture image used below:

```sh
make build
docker build -f tests/scenarios/Dockerfile -t cluster-brain-scenario-app:local .
kind create cluster --name cluster-brain-scenarios \
  --image kindest/node:v1.34.0@sha256:7416a61b42b1662ca6ca89f02028ac133a309a2a30ba309614e8ec94d976dc5a \
  --kubeconfig /tmp/cluster-brain-scenarios.kubeconfig
kind load docker-image cluster-brain-scenario-app:local --name cluster-brain-scenarios
mkdir -p artifacts/scenarios
./bin/scenarios \
  -kubeconfig /tmp/cluster-brain-scenarios.kubeconfig \
  -context kind-cluster-brain-scenarios \
  -image cluster-brain-scenario-app:local -pull-never \
  -out artifacts/scenarios/run-001 -allow-mutations
```

Use a new output name if `run-001` already exists. If cluster creation fails, stop
and inspect that error before proceeding. This runner creates its own namespace
on the dedicated test cluster. It does not require installing Cluster Brain there
and does not invoke a model. Successful output reports `complete` and cleanup
`deleted`; private results are in `artifacts/scenarios/run-001/report.json`.
See [scenario details](scenarios.md) for verification criteria and failure handling.

When finished with the dedicated test cluster:

```sh
kind delete cluster --name cluster-brain-scenarios
```

Delete only that test cluster. The dashboard upgrade and the incident checks have
separate cluster targets.

## 8. Use GPT or DeepSeek

Build/load the 0.5.0 image and upgrade as above. In Settings select **OpenAI (GPT)**
or **DeepSeek**, enter your API key, check **Allow paid inference**, enable AI and
save. Use your provider's model catalog to check access. Approve evidence sharing
for each investigation; provider billing and privacy terms apply. If your saved
allowlist is explicit, add `https://api.openai.com` or `https://api.deepseek.com`
first. See [AI setup](ai.md) for persistent Secret-backed settings and
[snapshot diagnosis](snapshot-diagnosis.md) to use the same models on saved data.
