# Q1 scenario coverage plan

This document defines the coverage target for the principal evaluation and the
runner changes needed to reach it. The current `internal/scenarios` harness is
intentionally small: one `Deployment`, one `Service`, five fixed phases, and two
fault mechanisms. That was sufficient for the feasibility study, but it is not
sufficient for a Q1 evaluation.

The machine-readable target is
[`tests/scenarios/q1-case-matrix.json`](../../tests/scenarios/q1-case-matrix.json),
validated by [`tests/test_q1_case_matrix.py`](../../tests/test_q1_case_matrix.py).

## Coverage target

- **3 applications**
  - `web`: HTTP Deployment with readiness/liveness probes and a Service.
  - `worker`: queue-like Deployment without a Service; startup depends on
    configuration/Secret references.
  - `batch`: one-shot Job with success/failure and optional PVC.
- **9 fault families**, at least six per application:
  1. readiness probe 404;
  2. unschedulable node selector;
  3. image pull failure;
  4. crash loop;
  5. missing ConfigMap;
  6. missing Secret;
  7. Service selector mismatch;
  8. unbound PVC;
  9. Job failure/backoff exhaustion.
- **18 cases** (3 applications × 6 faults) and **3 repetitions per case**:
  **54 verified runs** before exclusions.
- **Three phases per case**: baseline → fault → recovery. Each phase gets a
  verified observer snapshot.

## Case and phase contract

Each case is a private manifest with:

- stable case ID, application, fault family and expected outcome;
- a baseline manifest and image digest/tag;
- a fault mutation (server-side controller only);
- an observer predicate for the fault and recovery;
- explicit budgets/timeouts;
- a case digest and build pin.

The controller plan, expected outcome, fault label and condition mapping stay
private. The observer receives only a read-only namespace credential and
returns state; it never receives the plan. Model inputs are derived from the
observer snapshot, never from controller metadata.

## Fault matrix

| Fault | Mutation | Primary observer signal | Snapshot evidence |
|---|---|---|---|
| Readiness 404 | Patch readiness path to `/absent` | Pod Running, `PodReady=False`, `Unhealthy 404` event | Deployment, Pod, ReplicaSet, Events, Service/EndpointSlice |
| Unschedulable | Node selector to a nonexistent slot label | Pod Pending, `PodScheduled=False`, `FailedScheduling` | Deployment, Pod, Events, health finding `pod_unschedulable` |
| Image pull | Patch image to an unpullable tag/digest | `ImagePullBackOff`/`ErrImagePull` | Pod status, events |
| Crash loop | Patch command to an exit-nonzero entrypoint | `CrashLoopBackOff`, restart count | Pod status, events |
| Missing ConfigMap | Add `configMapKeyRef` to a missing object | `CreateContainerConfigError` | Pod status, events |
| Missing Secret | Add required `secretKeyRef` to a missing object | `CreateContainerConfigError` | Pod status, events |
| Service selector | Patch Service selector away from Pod labels | Ready Pod, zero ready endpoints | Service, EndpointSlice, Pod |
| PVC unbound | Add PVC with a nonexistent storage class | Pod Pending, unbound claim | Pod, PVC, events |
| Job failure | Bad command and low backoff limit | `Job Failed=True`, failed Pod | Job, Pod, events |

## Required runner changes

1. Generalize `appName`, labels, workload kind and Service presence out of
   `internal/scenarios/{workload,state,observe}.go`.
2. Add a case manifest loader and validator with stable case IDs and build pins.
3. Add fault mutators for the matrix; every mutation rechecks namespace and
   resource UID.
4. Extend observer predicates for image pull, crash loop, missing
   configuration/Secret, Service endpoints, PVC binding and Job failure.
5. Extend observer RBAC and snapshot kinds for ConfigMaps, Secrets (names only),
   PVCs, Jobs and CronJobs. Secret data must never enter the snapshot.
6. Extend `RunSeries` to execute a matrix, record case digests and repetitions,
   and reject duplicate or missing cases.
7. Add fake-client unit tests for every mutator and predicate, then a live
   integration run on a dedicated kind cluster.

## Acceptance criteria

- 18 cases × 3 repetitions = 54 runs recorded; any failed run is retained.
- Every phase is observer-verified and every namespace is cleaned up.
- Controller expectations and fault labels never enter observer/model input.
- Snapshots pass offline structural inspection.
- The case/build/expected-outcome ledger is private and reproducible.
- The human-review and security-suite artifacts are stored separately.

## Current blocker

The host used for this audit cannot create a reliable disposable kind cluster:
`fs.inotify.max_user_instances=128` causes node systemd to exit with "Too many
open files", and the shared scenario cluster could not synchronize its
informers under current load. The matrix and validator are ready; live runner
integration requires a dedicated/less-loaded Kubernetes host.

## Migration policy

The existing five-phase/two-fault harness remains unchanged so the historical
paper artifacts stay reproducible. The matrix runner should be additive and
selected by an explicit case-matrix flag. Do not silently change the historical
`scenarios/v1` plan or regenerate the paper's captures with new semantics.
