# Implementation status

Implemented:

- Direct OpenAI GPT, DeepSeek, Gemini, Anthropic and Z.ai GLM adapters,
  provider-specific credentials, paid consent and model discovery.
- Ollama and local OpenAI-compatible adapters for self-hosted inference.
- Informer inventory, resource details, events, and topology.
- Deterministic health findings with field-level evidence and suggested checks.
- Optional current Pod/Node CPU and memory metrics, configuration comparisons and
  stale/unavailable states.
- Reviewed related-resource investigations with scope fingerprints, bounded tools
  and per-resource evidence.
- Read-only Helm deployment with operator-token authentication.
- Optional Pod logs with bounded retrieval, evidence references and cancellation.
- Versioned evidence capture, offline freshness/identity checks, and budgeted
  retrieval with collection records.
- Optional structured interpretations with evidence references, uncertainty,
  abstention, and strict output validation.
- A disposable scenario controller with a separate observer and evidence-only
  artifacts. The original five-phase, two-fault lifecycle and namespace cleanup
  are covered by controlled client tests and a live Kubernetes 1.34 kind run.
- Fixed-context interpretation of saved evidence-only snapshots with private,
  separately recorded model results.
- Offline attempt reports with input-hash/contract validation, retained failures,
  duplicate detection, configuration groups and first/eventual completion counts.
- Private claim-review templates, immutable interpretation binding and separate
  review summaries with disagreement counts.
- Verified five-phase case import, fixed configuration/binary run plans,
  single-slot snapshot invocation and explicit missing/repeated/incompatible
  result coverage.
- Sequential batch execution with private synced intent/result ledgers, exclusive
  runner locks, cancellation, bounded dispatch and conservative crash recovery
  without automatic retries.
- Bounded scenario repetitions that recreate workloads in distinct namespaces,
  require successful cleanup between runs, reject identity/image drift and retain
  per-run evidence plus a series summary.

Next priorities:

- Extend the scenario harness to the public
  [case matrix](../../evaluation/cases/case-matrix.json) with an additive runner
  selected by an explicit case-matrix flag.
- Add fake-client tests for every new mutator and observer predicate before live
  integration runs.
- Keep the historical five-phase/two-fault harness reproducible.
- Add independent claim annotations, live-phase retrieval capture and comparable
  baselines without treating repeated responses as independent incidents.
- Continue the [reliable investigation roadmap](investigation-roadmap.md).

Durable history, OIDC/namespace-scoped authorization, and additional integrations
remain product backlog items; they are not prerequisites for offline evaluation.
Cluster writes require a separate approval, execution, and audit gateway. See
[limitations](../limitations.md) for current constraints.
