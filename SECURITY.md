# Security policy

## Supported versions

Cluster Brain is developed on the `main` branch. Security fixes are applied to
the current branch; older commits and locally modified builds are not supported.

## Reporting a vulnerability

Do not open a public issue for a suspected vulnerability.

Use the repository's **Security → Advisories → Report a vulnerability** flow to
open a private GitHub security advisory. Include:

- the affected revision or release;
- a minimal reproduction or proof of concept;
- the impact and required preconditions;
- any suggested mitigation;
- whether the issue involves credentials, cluster access, model-provider data,
  logs, notifications or a browser boundary.

Do not include real tokens, kubeconfigs, Secret values, provider keys or
production evidence in a report. Use synthetic examples or redact them.

## Scope

The project is read-only with respect to Kubernetes, except for the separate
opt-in scenario CLI. Relevant reports include authentication or authorization
bypasses, credential leakage, unsafe evidence capture, path traversal, SSRF or
endpoint-allowlist bypass, prompt-injection escalation, unsafe notification
delivery, and container or Helm hardening gaps.

The following are known limitations unless they cross a security boundary:

- the shared operator token grants cluster-wide read access;
- namespace filters are navigation, not authorization;
- evidence redaction is best effort;
- a configured model provider may route data elsewhere;
- the scenario CLI intentionally mutates only its own disposable namespace when
  explicitly enabled.

## Disclosure

Please allow time for a fix and coordinated disclosure. The maintainers will
acknowledge a complete report, investigate it, and credit reporters who request
credit. No bounty program is currently offered.
