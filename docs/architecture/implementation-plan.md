# Implementation status

Implemented:

- Informer inventory, resource details, events, and topology.
- Deterministic health findings with field-level evidence and suggested checks.
- Optional current Pod/Node CPU and memory metrics, configuration comparisons and stale/unavailable states.
- Reviewed related-resource investigations with scope fingerprints, bounded tools and per-resource evidence.
- Read-only Helm deployment with operator-token authentication.
- Optional Pod logs and Ollama/OpenRouter investigations with bounded tools, evidence references, and cancellation.

Next priorities:

1. Durable change history and conversations with retention controls.
2. OIDC and namespace-scoped user authorization.
3. Additional providers and K8sGPT/HolmesGPT adapters.

Cluster writes require a separate approval, execution, and audit gateway. See [limitations](../limitations.md) for current constraints.
