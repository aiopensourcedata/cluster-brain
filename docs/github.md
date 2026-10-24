# GitHub and day-to-day development

Repository: [aiopensourcedata/cluster-brain](https://github.com/aiopensourcedata/cluster-brain).

Clone the source with an account that has repository access:

```sh
git clone https://github.com/aiopensourcedata/cluster-brain.git
cd cluster-brain
```

Commit identity is local Git configuration, separate from GitHub login. In a new checkout, set your name and GitHub noreply email before committing:

```sh
git config user.name "Your name"
git config user.email "YOUR_GITHUB_NOREPLY_EMAIL"
```

## Connect this computer

Install the official GitHub CLI (`gh`), then authenticate through GitHub's browser flow:

```sh
gh auth login --hostname github.com --git-protocol https --web
gh auth setup-git --hostname github.com
gh auth status
```

On the initial development machine, the checksum-verified CLI was installed at `~/.local/bin/gh`. If your shell cannot find it, run `export PATH="$HOME/.local/bin:$PATH"` and add that directory to your shell's normal PATH configuration. Authentication credentials are managed by GitHub CLI, never this repository. Do not paste access tokens into source files, remote URLs, issue comments, or chat.

## Verify and update an existing checkout

```sh
git remote -v
git status
git pull --ff-only
```

Before committing your changes:

```sh
go test -race ./...
go vet ./...
go build -buildvcs=false -o bin/cluster-brain ./cmd/api
cd apps/web
npm ci
npm run build
npm run format:check
cd ../..
```

Review and push:

```sh
git add --patch
git diff --cached --check
git diff --cached
git commit -m "Describe the change"
git push
```

`git add --patch` selects changes to already tracked files; add new files explicitly with `git add path/to/new-file`. Confirm `git status` before committing. The ignore rules exclude frontend dependencies, generated bundles, binaries, browser test results, local environment files, private keys, kubeconfigs, and tool credential directories.

## Run the dashboard

Use the [README](../README.md) to build the OCI image and install with Helm. Cluster Brain's local address is **http://127.0.0.1:8081**:

```sh
kubectl -n cluster-brain port-forward service/cluster-brain 8081:80
```

For frontend development, follow [local development](development.md): the Go API listens on 8081 and Vite on 5173. The frontend proxy forwards `/api` to 8081. A valid development kubeconfig and an operator token are required; the dashboard does not use mock data.

The source release implements read-only inventory, events and topology. AI integrations, logs, metrics, durable history and multi-user identity remain future work; see [limitations](limitations.md). Pushing source does not publish an OCI image or install the software into a cluster.
