# Local development

Use Go 1.26+, Node.js 22.17+ (or a compatible newer LTS), npm, and an explicitly selected development kubeconfig. Never point tests at a production cluster. Tests using the fake dynamic client do not need a running cluster.

```sh
go mod download
go test -race ./...
go build -buildvcs=false -o bin/cluster-brain ./cmd/api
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

SIGTERM/SIGINT stop the HTTP server and informer workers. Logs are JSON; authentication headers, raw resources and event messages are not written by the application logger. client-go may log API errors and resource names. Avoid privileged kubeconfigs in shared environments.

`make test`, `make build`, `make web` and `make image` wrap the standard commands. `tests/installation.sh` verifies a deployed release in a named disposable kubeconfig and namespace; it does not create or delete a cluster.

To exercise the actual installed browser UI, start a local port-forward on 18080, then run `CB_TEST_TOKEN_FILE=/path/to/token npm run test:e2e` in `apps/web`. It uses `/usr/bin/google-chrome` by default; override `CB_TEST_CHROME` for another installed Chromium binary. The browser test deliberately uses a disposable real workload (`tests/fixtures/workload.yaml`), not mocked API data. `npm run format:check` verifies frontend formatting. Headless Chrome runs without its sandbox in the test runner only; never use this setting to browse untrusted sites.

Build commands use `-buildvcs=false` so this source tree also builds in environments providing an empty/read-only `.git` mount. A normal Git checkout can omit that flag to embed VCS metadata.
