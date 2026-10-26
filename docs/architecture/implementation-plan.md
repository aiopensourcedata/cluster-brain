# Implementation status

Implemented:

- Direct GPT and DeepSeek adapters through the official OpenAI Go SDK, provider-specific credentials, paid consent and model discovery.

- Informer inventory, resource details, events, and topology.
- Deterministic health findings with field-level evidence and suggested checks.
- Optional current Pod/Node CPU and memory metrics, configuration comparisons and stale/unavailable states.
- Reviewed related-resource investigations with scope fingerprints, bounded tools and per-resource evidence.
- Read-only Helm deployment with operator-token authentication.
- Optional Pod logs and Ollama/OpenRouter/OpenAI/DeepSeek investigations with bounded tools, evidence references, and cancellation.
- Versioned evidence capture, offline freshness/identity checks, and budgeted retrieval with collection records.
- Optional structured interpretations with evidence references, uncertainty, abstention, and strict output validation.
- Initial disposable scenario controller with a separate observer and evidence-only artifacts; all five phases and namespace cleanup verified on a live Kubernetes 1.34 kind cluster.

- Fixed-context interpretation of saved evidence-only snapshots with private, separately recorded model results.
- Offline attempt reports with input-hash/contract validation, retained failures, duplicate detection, configuration groups and first/eventual completion counts.
- Private claim-review templates, immutable interpretation binding and separate human-review summaries with disagreement counts.
- Verified five-phase case import, fixed configuration/binary run plans, single-slot snapshot invocation and explicit missing/repeated/incompatible result coverage.
- Sequential batch execution with private synced intent/result ledgers, exclusive runner locks, cancellation, bounded dispatch and conservative crash recovery without automatic retries.

Next priorities:

Continue the [reliable investigation roadmap](investigation-roadmap.md) with
independent planned repetitions, live-phase model capture, extension of the incident harness, and comparable
baselines with independent annotation.

Durable history, OIDC/namespace-scoped authorization, and additional integrations
remain product backlog items; they are not prerequisites for offline evaluation.

Cluster writes require a separate approval, execution, and audit gateway. See [limitations](../limitations.md) for current constraints.
