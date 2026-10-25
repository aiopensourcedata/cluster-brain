# Implementation status

Implemented:

- Informer inventory, resource details, events, and topology.
- Read-only Helm deployment with operator-token authentication.
- Optional Pod logs and Ollama/OpenRouter investigations with bounded tools, evidence references, and cancellation.

Next priorities:

1. Metrics integration and resource utilization.
2. Durable change history and conversations with retention controls.
3. OIDC and namespace-scoped user authorization.
4. Additional providers and K8sGPT/HolmesGPT adapters.

Cluster writes require a separate approval, execution, and audit gateway. See [limitations](../limitations.md) for current constraints.
