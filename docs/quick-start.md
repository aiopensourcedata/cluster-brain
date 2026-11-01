# Build, install and run checks

## 1. Get the latest code

From your existing checkout:

```sh
git pull --ff-only
```

Stop if this reports local changes or diverged history. Preserve your work before
resolving it; do not reset the checkout blindly.

## 2. Build the current dashboard image

```sh
CB_IMAGE_TAG="$(git rev-parse --short HEAD)-$(date -u +%Y%m%d%H%M%S)"
make image IMAGE_TAG="$CB_IMAGE_TAG"
```

The build uses your current checkout, checks base images, and gives this build a
unique tag. No registry image is published.

## 3. Install in kind

Choose the cluster for your Cluster Brain installation:

```sh
kind get clusters
kubectl config get-contexts
```

Replace `YOUR_CLUSTER` below with that kind cluster name. These commands create a
new release using an existing authentication Secret. Create the namespace and
Secret as shown in the [README](../README.md) first. If a release already exists,
stop here and preserve its settings and Secret. The installation target is separate
from the disposable incident-test cluster created later.

```sh
CB_CLUSTER=YOUR_CLUSTER
CB_CONTEXT="kind-$CB_CLUSTER"

kind load docker-image "cluster-brain:$CB_IMAGE_TAG" --name "$CB_CLUSTER"
helm install cluster-brain deploy/helm/cluster-brain \
  --kube-context "$CB_CONTEXT" -n cluster-brain \
  --set auth.existingSecret=cluster-brain-auth \
  --set-string image.tag="$CB_IMAGE_TAG" \
  --wait --timeout 3m
kubectl --context "$CB_CONTEXT" -n cluster-brain \
  get deployment cluster-brain -o jsonpath='{.spec.template.spec.containers[0].image}'
```

The final command should show `cluster-brain:$CB_IMAGE_TAG` with the build tag
expanded, unless you use a custom repository. For custom release/namespace names, substitute them consistently.
For registry-backed installations, push your built image and use the matching
repository/tag as described in [installation](installation.md).

## 4. Open the UI

Start a port-forward:

```sh
kubectl --context "$CB_CONTEXT" -n cluster-brain \
  port-forward service/cluster-brain 8081:80
```

Open **http://127.0.0.1:8081** with your operator token. The assistant has a **Structured answer** option. Provider settings saved only in the UI are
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

Delete only that test cluster. The dashboard installation and the incident checks have
separate cluster targets.

## 7. Use GPT or DeepSeek

Build and install from your current checkout as above. In Settings select **OpenAI (GPT)**
or **DeepSeek**, enter your API key, check **Allow paid inference**, enable AI and
save. Use your provider's model catalog to check access. Approve evidence sharing
for each investigation; provider billing and privacy terms apply. If your saved
allowlist is explicit, add `https://api.openai.com` or `https://api.deepseek.com`
first. See [AI setup](ai.md) for persistent Secret-backed settings and
[snapshot diagnosis](snapshot-diagnosis.md) to use the same models on saved data.
