# Local development

Use Go 1.26.10+, Node.js 22.17+ (or a compatible newer LTS), npm, and an explicitly selected development kubeconfig. Never point tests at a production cluster. Tests using the fake dynamic client do not need a running cluster.

```sh
go mod download
go test -race ./...
go build -o bin/cluster-brain ./cmd/api
cd apps/web
npm ci
npm run build
cd ../..
export KUBECONFIG=/path/to/development-kubeconfig
export CB_AUTH_TOKEN="$(openssl rand -hex 32)"
./bin/cluster-brain
```

The API defaults to `127.0.0.1:8081` and serves `apps/web/dist`. Enter the value of `CB_AUTH_TOKEN` in the login page. Keep credentials out of source control and terminal recordings.

For frontend hot reload, run `npm run dev` in `apps/web` while the API runs on port 8081. Vite binds loopback and proxies `/api` to the backend. Visit `http://127.0.0.1:5173`. Vite is development-only; the production image serves the compiled UI directly.

Configuration:

| Variable | Default / requirement |
|---|---|
| `CB_AUTH_TOKEN` | Required, at least 32 characters after trimming whitespace; installation-scoped operator credential |
| `KUBECONFIG` | If set, overrides in-cluster credentials; use an explicit file path |
| `CB_LISTEN` | `127.0.0.1:8081` locally; image uses `0.0.0.0:8080` |
| `CB_WEB_DIR` | `apps/web/dist` locally; `/app/web` in image |
| `CB_METRICS_ENABLED` | `false`; optional current Pod/Node Metrics API collection every 30 seconds |
| `CB_LOGS_ENABLED` | `false`; opt-in bounded Pod log access |
| `CB_AI_DISABLED` | `false`; hard-disable AI when true |
| `CB_AI_ENABLED` | `false`; initial provider activation |
| `CB_AI_PROVIDER` | `ollama` or `openrouter` |
| `CB_AI_ENDPOINT`, `CB_AI_MODEL` | Approved origin and provider model; OpenRouter defaults to `https://openrouter.ai` and `openrouter/free`; see [AI setup](ai.md) |
| `CB_AI_ALLOWED_ENDPOINTS` | Comma-separated exact trusted origins; defaults include loopback Ollama on 11434 and `https://openrouter.ai`; explicit values replace defaults |
| `CB_AI_API_KEY` | Server-side credential; required for enabled OpenRouter, optional for Ollama/proxy |
| `CB_AI_ALLOW_PAID_MODELS` | `false`; explicit OpenRouter paid model/routing opt-in |
| `CB_AI_CONTEXT_TOKENS` | 4096 by default; 2048–16384, evidence/history budgets scale with it |

SIGTERM/SIGINT stop the HTTP server and informer workers. Logs are JSON; authentication headers, raw resources and event messages are not written by the application logger. client-go may log API errors and resource names. Avoid privileged kubeconfigs in shared environments.

`make test`, `make build`, `make web` and `make image` wrap the standard commands. `tests/installation.sh` verifies a deployed release in a named disposable kubeconfig and namespace; it does not create or delete a cluster.

See [testing](testing.md) for integration and browser tests.

`make build` also builds the standalone `bin/scenarios` developer command. Its
explicit mutation flags apply only to an isolated disposable cluster. See
[incident checks](scenarios.md); it is not part of the dashboard runtime.
