#!/usr/bin/env bash
set -euo pipefail

base_ref="${1:-main}"
count="${BENCH_COUNT:-5}"
packages="./internal/cluster ./internal/topology ./internal/findings ./internal/tools"

if ! command -v benchstat >/dev/null 2>&1; then
  go install golang.org/x/perf/cmd/benchstat@latest
  export PATH="$(go env GOPATH)/bin:$PATH"
fi

tmp="$(mktemp -d)"
base="$(git merge-base HEAD "$base_ref")"
git worktree add --detach "$tmp/base" "$base" >/dev/null
cleanup() {
  git worktree remove --force "$tmp/base" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap cleanup EXIT

(
  cd "$tmp/base"
  go test -run '^$' -bench=. -benchmem -count="$count" $packages >"$tmp/base.txt"
)
go test -run '^$' -bench=. -benchmem -count="$count" $packages >"$tmp/new.txt"
benchstat "$tmp/base.txt" "$tmp/new.txt"
