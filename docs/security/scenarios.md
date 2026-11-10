# Scenario runner boundary

The dashboard/API keeps read-only Kubernetes permissions. `cmd/scenarios` is a
separate developer tool and is absent from the production image entry point,
Helm workload, and API dependency graph. It is not an AI action gateway.

The controller requires an explicitly selected trusted kubeconfig/context with
permission to create/delete a test namespace, manage its ServiceAccounts, Role,
RoleBinding, Deployment and Service, request an observer token, and list nodes
for a no-match selector check. It also reads test workload state for verification.
No cluster role/binding, node, existing namespace or external workload is modified.

The evidence client is constructed afresh with the observer token and public TLS
trust settings. Admin certificates, passwords, exec/auth plugins, impersonation,
and custom credential transport are not inherited. Observer RBAC grants only
namespace-local `get/list` on the supported resources. Standard authenticated
self-access review capability is required; the runner checks it rather than
assuming authorization. It does not grant extra permissions to make checks pass.

Context prefix, loopback HTTPS and explicit mutation consent are safeguards.
They cannot establish cluster ownership or make a malicious kubeconfig safe.
Use only trusted local kind configurations and an exclusively reserved cluster.
The new namespace is private to the run; do not introduce other workloads there.

The workload has restricted Pod security, no token mount, no writable root,
capabilities, host access or public service. Resource requests/limits bound the
small fixture. Tests inject only a readiness-path error or a no-match node
selector into the created Deployment. Fixed typed operations accept no shell,
user-supplied manifests, model-generated instructions or arbitrary API paths.
No NetworkPolicy is installed; namespace ownership does not provide network
isolation. Use the trusted fixture image on a dedicated test cluster.

Cleanup uses the recorded namespace identity and owner label. These checks and
subsequent API operations are not a transaction; another privileged actor must
not replace/adopt test resources during a run. Replacement or ownership changes
cause refusal rather than broad cleanup. Cancellation uses a separate bounded
cleanup context; unavailable APIs/finalizers can require manual cleanup.

`-repetitions` reuses this boundary sequentially. Each lifecycle creates a new
namespace and observer credentials; cleanup must complete before the next run.
The series rejects reused run/namespace identities and runtime-image drift,
stops on failure, and never retries an uncertain injection. Its plan and summary
are controller-only files, not model context. A killed series is not resumed;
inspect retained identities and any leftover namespace before a separate new
series. No additional Kubernetes permissions or fault types are introduced.

Private expected outcomes never enter the observer's input. Evidence files can
contain sensitive operational context despite redaction. No provider is called,
no admin/observer credential is stored, and there are no automatic artifact
uploads. Detailed failure messages from Kubernetes are reduced to error codes.
The live Kubernetes 1.34 validation run completed the observer self-access
review gate before workload creation. Individual review responses were not
archived. Credential-transport isolation also has controlled HTTP coverage; the
selected reviews are not an exhaustive authorization proof.
