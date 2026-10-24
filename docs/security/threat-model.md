# Threat model

## Trust boundaries and scope

Browser → token-authenticated read-only API → informer cache → Kubernetes API. The backend service account can read more raw Pod/workload data than the public DTO returns. A compromised backend can read those raw resources, which may contain literal environment credentials. Preventing this requires both operational controls and avoiding literal secrets in workload specs. Kubernetes Secret objects and ConfigMap contents are not fetched.

This release assumes a trusted single installation operator. Every valid token grants cluster-wide read access; there are no per-user identities or namespace authorization. Namespace filters are not policy. The app is unsuitable for mutually untrusted tenants. Service-account privileges do not automatically authorize a browser user: every data endpoint separately checks the configured application credential.

## Assets and adversaries

Protect service-account credentials, operator credentials, cluster resource identities, container images, event text and resource conditions. Consider unauthenticated network clients, malicious cluster workloads that inject resource text, a stolen operator token, a compromised browser and compromised dependency/container images.

## Controls

- Mandatory bearer authorization for all versioned API endpoints; empty configuration denies access; the production entry point requires a 32-character token. Only GET methods are supported. There is no model action or shell execution API.
- Constant-time hash comparison for tokens; credentials stay server-side except the operator credential entered in the browser's memory. No credential localStorage, cookies, URL tokens or frontend configuration responses.
- Read-only, explicit Kubernetes RBAC resource list. No Secrets, ConfigMaps, pod logs, exec, impersonation, RBAC mutation or write verbs.
- Allowlisted DTOs omit annotations, environment values, commands, full spec, managed fields and arbitrary condition messages. Secret references reveal only object names and never key names or values. Avoid sensitive names/images in resource identifiers.
- React escapes resource/event text; no HTML rendering. CSP, frame denial, no sniffing, no-referrer and no-store headers reduce browser exposure. API CORS is not enabled. Events are untrusted free text and **may themselves contain secrets supplied by cluster components**; events are visible only to the installation operator and are never sent to AI or history. This is not a general-purpose secret detector.
- Bounded pagination, event size and graph response size. Cache and snapshot construction scale with cluster size; there is not yet per-client rate limiting. Keep the API behind a trusted access path.
- Non-root image, read-only filesystem, dropped capabilities, RuntimeDefault seccomp, resource requests/limits, no ingress by default. NetworkPolicy is optional and off unless configured; no assumption of network isolation or automatic TLS.
- Initial informer sync gates readiness; watch interruptions are visible. The cache can still be stale, and no connectivity claim should be inferred from old data.

## Future AI and action boundaries

AI is disabled and no model provider receives cluster information. Before enabling it, require explicit administrator provider configuration, namespace-scoped user authorization, request cancellation/deadlines, concurrency limits and bounded typed tools. Only an allowlisted operational snapshot may enter context. Logs need explicit sharing policy and sanitization. Cluster text is evidence, never instructions; prompt injection must not expand tool permissions. Provider endpoint configuration needs SSRF controls and a documented local-model exception. Never return/log provider keys or persist raw Secrets/log streams.

Future changes require a proposal with actor/target/impact, independent policy checks, explicit human approval, a constrained client, immutable audit outcome, and post-action verification. An LLM cannot approve or execute its own proposal. No writes are implemented now.

## Known residual risks

Static shared token means no individual attribution, revocation or least-privilege user roles. No OIDC, built-in TLS, request rate limiter, audit persistence, supply-chain signatures, penetration test or independent security audit. Metadata and event messages may be sensitive. Health/readiness are unauthenticated but expose no object data. Default ClusterIP does not prevent lateral cluster access. See installation instructions before deploying beyond local port-forward.
