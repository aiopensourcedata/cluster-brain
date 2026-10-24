# Verification record — 2026-10-24

These checks were executed in this workspace. This records the first read-only milestone, not completion of the larger AI product roadmap.

## Environment

- Initially empty application tree with an empty/read-only `.git` mount; `git status` could not run. No existing application files were overwritten and no commit was created.
- Go 1.26.2 downloaded into `/tmp/cluster-brain-toolchain`; build/test caches isolated under `/tmp`.
- Node.js 22.17.1, npm 10.9.2, Helm 4.3.1, Docker 28.1.1, kind 0.30.0.
- Real installation target: disposable kind cluster `cluster-brain-test`, Kubernetes **1.34.0**, one control-plane node. Other Kubernetes versions have not been verified. Chart API minimum is 1.30; this is not a compatibility certification for all versions above that minimum.
- Final local OCI image: `cluster-brain:0.1.0`, image ID `sha256:af1b3db41b99cea8a9d1628276c435ffd72143fc0dbbffc27e54f673e0218d73`. Test-only tags were used to force fresh rollouts during upgrades.

## Passed checks

| Check | Observed result |
|---|---|
| `go test -race ./...` | Passed (with isolated GOCACHE/GOPATH and bounded build parallelism). Covers restricted summaries, Running/Ready distinction, real informer machinery with fake dynamic client create/update/delete, clean shutdown, forbidden-list unsynced state, token authorization, API filtering/bounds/errors, graph UID/namespace validation and secret-reference omission. |
| `go vet ./...` | Passed. |
| `go build -buildvcs=false -o bin/cluster-brain ./cmd/api` | Passed. VCS stamping disabled because this environment has no usable Git metadata. |
| `npm run build` | Passed locally and in the OCI build. TypeScript validation and production Vite build. Graph code loads as a separate chunk. |
| `npm run format:check` | Passed. |
| `helm lint ... --set auth.existingSecret=cluster-brain-auth` | Passed for default chart and with `networkPolicy.enabled=true`. Only informational icon recommendation. |
| `docker build -t cluster-brain:0.1.0 .` | Passed. Final image contains API, compiled UI and Apache-2.0 license, running as non-root. |
| Helm install `--wait` | Passed. Ready informers and UI with no AI/database/observability configuration. |
| Helm upgrades `--wait` | Passed, through release revision 3. Existing auth Secret retained and same operator token continued working. |
| `tests/installation.sh` | Passed against the real release. Created actual Deployment/Service/Ingress resources; checked Nodes/Namespaces/Pods; resource details and Events; Deployment/ReplicaSet/Pod owner edges; EndpointSlice targets; selectors; Ingress references; name-only Secret references. Sensitive literal fixture value absent from all checked responses. |
| API authentication | Missing credential received 401; unsupported Secret kind received 400; token was absent from returned data. |
| Kubernetes RBAC | Service account could list Pods; authorization checks denied Secrets, pod logs, exec, Pod deletion and Deployment patching. Actual Secret and Pod log GET requests returned Forbidden. |
| Final API smoke | Passed again against the final image: real inventory, sanitized details, Events, topology, redaction, authorization and AI-disabled status. |
| `npm run test:e2e` | **2 passed** against the final installed image in Chrome: overview, actual workload details, graph, settings, AI-disabled availability, desktop/mobile layout, mobile disconnect, invalid credentials and memory-only credential behavior across reload. No browser runtime errors in the main flow. |
| Helm uninstall `--wait` | Passed. |

The first kind startup failed before Kubernetes booted because the host inotify instance limit was exhausted. With explicit approval, it was temporarily raised from 128 to 1024; the test cluster was then created successfully. After verification, the release and cluster were removed and the setting was restored to **128**. Temporary cluster credentials and operator token were removed. Built images and source build artifacts remain available locally.

The expanded browser test initially exposed a hidden mobile Disconnect control. CSS was fixed and both browser tests passed afterward. An early RBAC test used kubectl's ambiguous `pods/log` syntax; it was corrected to `pods --subresource=log` and backed by an actual forbidden log request. An early build attempt during an edit failed; the final build, vet and race test runs passed.

## Not verified / not implemented

- AI provider success/failure, model tools, streaming/cancellation and prompt-injection defenses: not implemented, not tested. No external model calls were made.
- Metrics, bounded logs, PostgreSQL history, OIDC/per-user authorization, write actions: not implemented.
- NetworkPolicy enforcement, ingress/TLS gateway deployment, multi-node/large-cluster behavior, other Kubernetes versions, disconnected API recovery chaos tests: not exercised. Policy rendering is not proof of CNI enforcement.
- No independent security audit, penetration test, container vulnerability scan, release signing or SBOM verification. Unit/RBAC tests establish specific boundaries, not production security certification.

See [limitations](limitations.md), [security model](security/threat-model.md) and [installation](installation.md) before using this outside a private development environment.
