# Implementation status

Implemented:

- Informer inventory, resource details, events, and topology.
- Deterministic health findings with field-level evidence and suggested checks.
- Read-only Helm deployment with operator-token authentication.
- Optional Pod logs and Ollama/OpenRouter investigations with bounded tools, evidence references, and cancellation.

Next priorities:

1. Current resource metrics via the optional Kubernetes Metrics API.
2. Bounded related-resource AI investigations with explicit scope consent.
3. Durable change history and conversations with retention controls.
4. OIDC and namespace-scoped user authorization.
5. Additional providers and K8sGPT/HolmesGPT adapters.

Cluster writes require a separate approval, execution, and audit gateway. See [limitations](../limitations.md) for current constraints.
