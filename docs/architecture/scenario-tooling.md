# Scenario tooling decision

The current harness uses a small standalone Go controller and the existing
Kubernetes client, evidence DTOs and tools. It covers one fixture and two
namespace-local faults. It has no Python environment, Ansible, telemetry stack,
model provider or deployment framework dependency.

The focused upstream review found useful broader integration paths:

| Project | Existing interface and fit | Decision |
|---|---|---|
| [AIOpsLab](https://github.com/microsoft/AIOpsLab) | Provides workload deployment, fault generation, telemetry and agent orchestration; its documented service exposes problem/agent discovery and simulation endpoints. Repository declares MIT licensing. | Candidate for an adapter when adding multi-service workloads. Keep its deployment/controller credentials outside Cluster Brain's investigator. |
| [ITBench](https://github.com/itbench-hub/ITBench) | Provides Kubernetes scenario/deployment tooling and agent integration across operational tasks. Repository declares Apache-2.0 licensing. | Candidate for reusing existing scenarios after the small lifecycle and artifact boundary is validated. |

See their [AIOpsLab setup/interfaces](https://github.com/microsoft/AIOpsLab/blob/main/README.md)
and [ITBench scenario documentation](https://github.com/itbench-hub/ITBench/blob/main/documentation/getting-started/scenarios.md).
The frameworks' wider deployment assumptions are unnecessary for this smoke
slice. This decision does not substitute a new general-purpose fault framework
for either project. No upstream code, manifests or dependencies were copied or
vendored, and no compatibility adapter is claimed implemented. Recheck licenses,
notices and pinned interfaces before adopting specific artifacts.
