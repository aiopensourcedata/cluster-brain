# Contributing

Start with [local development](docs/development.md), the [API contract](docs/api.md) and [threat model](docs/security/threat-model.md). Use a disposable Kubernetes cluster. Keep changes small, document user-visible behavior and update limitations when a feature becomes available.

Run `go test -race ./...`, `go vet ./...`, `go build -buildvcs=false ./cmd/api`, and `npm ci && npm run build` in `apps/web`. Run `npm run format:check` for frontend formatting. Lint/render the Helm chart with a test auth Secret name. For Kubernetes behavior, add meaningful informer/API tests and run the disposable installation smoke test when deployment or RBAC changes. Run the Playwright browser test against the installed release as described in the development guide.

Do not add cluster write verbs, provider credentials in browser responses, raw Secrets/specs, shell tools or fake dashboard data. New AI tools require authorization, validated inputs, bounded output and evidence references. Review third-party licenses before reuse and preserve required notices. Contributions are licensed under Apache-2.0.

For a security issue, do not post credentials, kubeconfigs or raw logs in an issue. Until this project has a dedicated private disclosure channel, report privately to the repository maintainer using their hosting profile's contact method. Do not assume this workspace has an established security response team.
