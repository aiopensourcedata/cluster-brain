# Disposable incident checks

`bin/scenarios` runs a small HTTP workload through five verified phases on a
dedicated local kind cluster. It creates and deletes its own namespace and saves
private, machine-readable results. It requires no AI provider or database.

This is the initial smoke harness: one application, two faults, and recovery
checks. Saved snapshots can be [interpreted separately](snapshot-diagnosis.md).
Broader applications, live model investigations, workload generation, and
adapter integration are remaining work. The dashboard's Kubernetes client remains
read-only; this separate command owns test-only mutations.

## Build and run

Use a disposable cluster with a `kind-cluster-brain-*` context and loopback HTTPS
API endpoint. An explicit kubeconfig, context, image, new output directory and
`-allow-mutations` are required. The runner never falls back to your current
context or in-cluster credentials. Context naming is a guard, not proof that a
cluster is disposable: inspect the selected configuration first.

```sh
make build
docker build -f tests/scenarios/Dockerfile -t cluster-brain-scenario-app:local .

kind create cluster --name cluster-brain-scenarios \
  --image kindest/node:v1.34.0@sha256:7416a61b42b1662ca6ca89f02028ac133a309a2a30ba309614e8ec94d976dc5a \
  --kubeconfig /tmp/cluster-brain-scenarios.kubeconfig
kind load docker-image cluster-brain-scenario-app:local \
  --name cluster-brain-scenarios
mkdir -p artifacts/scenarios

./bin/scenarios \
  -kubeconfig /tmp/cluster-brain-scenarios.kubeconfig \
  -context kind-cluster-brain-scenarios \
  -image cluster-brain-scenario-app:local -pull-never \
  -out artifacts/scenarios/run-001 -allow-mutations

./bin/investigation inspect -in artifacts/scenarios/run-001/phase-001.json
```

Use the repository's fixture image: it listens on 8080, serves `/ready` and
`/live`, and returns 404 for `/absent`. It runs as UID 65532 with a read-only root
filesystem, no capabilities, no mounted ServiceAccount token, and resource
requests/limits. Its Service is ClusterIP; it creates no ingress, NodePort,
host-networked Pod, privileged container, or node fault.

For registry-hosted images, prefer `repository@sha256:...` and omit `-pull-never`.
Explicit non-`latest` tags support images loaded into kind; they are mutable input.
The first healthy phase records the runtime image ID, and later available image
IDs must match it. Unscheduled Pods have no runtime image ID; none is invented.
The runner does not publish or push images. A different image must implement the
same HTTP behavior and non-root runtime requirements.

## Verification

| Phase | Required observations |
|---|---|
| Baseline | Deployment observes its generation with one updated/ready/available replica; one active owned Pod is Ready; Service exists and a ready EndpointSlice targets that Pod UID. |
| Incident 1 | Updated Pod is Running but not Ready with zero restarts, the injected readiness path, and an `Unhealthy` event for its UID reporting 404. |
| Recovered 1 | Readiness path is restored and the healthy conditions hold again. |
| Incident 2 | Node selector has no matching node, updated Pod is Pending with `PodScheduled=False/Unschedulable`, and a matching `FailedScheduling` event. |
| Recovered 2 | Selector is removed and healthy conditions hold again. |

Each phase must match twice, a second apart by default, within its timeout. The
read-only observer must independently see matching state before evidence is
exported. Generation, deployment ownership, Pod image and event/endpoint UIDs are
checked. These are Kubernetes state/readiness checks, not end-user latency,
throughput, error-budget, or availability measurements.

`-phase-timeout` defaults to two minutes and accepts positive durations up to
five minutes. REST calls have a ten-second timeout. Ctrl-C/SIGTERM cancels the
run and starts separately bounded cleanup. Exit status is nonzero for failures,
timeouts, permissions mismatches, image drift, or incomplete cleanup.

## Results and privacy

The output directory must not exist. It is created with mode `0700`, files use
`0600`, and existing files are never overwritten. Default artifact paths are
ignored by Git. Each file is limited to 2 MiB.

- `controller.json`: private run/namespace mapping and expected phase plan.
- `report.json`: `cluster-brain/scenarios/v1` run outcome, verification flags,
  phase timings/timeouts, poll interval, image IDs, build revision/dirty status
  when available, sanitized error codes and cleanup outcome.
- `phase-000.json` through `phase-004.json`: verified phase evidence in the existing
  `cluster-brain/evidence/v1` format. `run.mode` is `evidence-only`; provider/model
  and answer are empty, and no diagnosis is generated.

Only the controller reads expectations. The observer receives a bounded namespace
snapshot, not the controller plan. Workload names/labels contain no fault names.
Exports reuse normalized inventory, findings, events and topology tools, with
`source: scenario-snapshot`. Raw specifications, credentials, Secrets and logs
are not exported. Event text still uses best-effort redaction: inspect operational
context before sharing. Do not send controller/report files to a model.

Snapshots use separate API reads; they are not atomic, continuously synchronized
informers, or proof of source freshness. Related scope can be partial/truncated.
Snapshot lists are capped at 100 per supported resource kind, exported scope at
eight resources, and evidence at 24 entries. An evidence/list overflow fails the
phase instead of marking incomplete data verified. Service endpoint health
findings that require informer sync may be unavailable in this snapshot mode.

Successful prior phases remain recorded if a later phase fails. A phase that
times out or cannot export evidence has `verified: false`; no successful bundle
is fabricated. Failed phase snapshots and live-phase model investigation capture are not
implemented yet. The evidence-only mode is not an AI diagnosis or accuracy score.

## Cleanup and permissions

The runner creates a random `cb-check-*` namespace and refuses to adopt an existing
one. It changes only its Deployment and namespace-local test resources. It uses
a node list to verify that the scheduling selector matches nothing, but changes
no node. Cleanup checks namespace UID and run label, uses UID/resource-version
delete preconditions, and waits up to 60 seconds for namespace disappearance.
It refuses changed ownership/identity and never deletes a replacement namespace.

The separate observer has only namespace-local `get/list` on Pods, Services,
Events, Deployments, ReplicaSets and EndpointSlices. A short-lived token stays in
memory. Self-access reviews check allowed reads and denied Secrets, logs, exec,
Deployment patching, default-namespace Pod listing and node listing. Unexpected
privileges abort before workload creation. These are specific checks, not proof
about every possible authorization rule. See [security](security/scenarios.md).

A forced process kill or an unreachable API can leave the test namespace behind.
Reserve it exclusively for the run. Inspect `controller.json`, verify the context,
namespace UID and ownership label, and remove it manually only after confirming
ownership. The runner never removes namespace finalizers or resets host limits.

## Verified scope and troubleshooting

Controlled Kubernetes-client tests cover all five phases, guardrails, failure,
timeout, cancellation, authorization mismatches, artifact sanitization, image
metadata and namespace cleanup. The fixture image was built and run as a non-root,
read-only container: `/`, `/ready`, `/live` returned 200 and `/absent` returned 404.

A live single-node Kubernetes 1.34 kind run completed on 2026-10-25: all five
phases were verified, all five exported bundles passed offline validation, and
the owned namespace was deleted. The cluster remained running with a Ready node.
The full run took about 55 seconds including setup and cleanup; this is not a
recovery-performance measurement. The observer's authorization gate completed;
individual access-review responses were not archived separately.

Four snapshots reported bounded related-scope truncation. The runner binary was
built from a modified working tree, as recorded in its report; repeat comparison
runs should use a clean, pinned build. No model was called and no diagnosis
accuracy was measured. Raw local artifacts remain private and are not committed.

An earlier bootstrap failed allocating a systemd inotify object. After the host
limits were raised by the operator, the test cluster booted successfully. The
runner never changes host limits or removes existing clusters.
