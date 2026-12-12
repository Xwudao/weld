#!/usr/bin/env bash
# Replay real releases rather than constructing a current manifest with older
# version numbers. Pin the commits so a moved tag cannot change the fixture.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GOWORK=off
unset PG_TEST_DSN

go build -o "$work/weld" ./cmd/weld

replay() {
  local version=$1 revision=$2 payload=$3
  local src="$work/$version" project="$work/$version/demo"
  echo "Testing upgrade from $version"
  mkdir "$src"
  git archive "$revision" | tar -x -C "$src"
  (
    cd "$src"
    go run ./cmd/weld new demo --module example.org/demo --with http
  )
  (
    cd "$project"
    local seam=internal/httpserver/middleware.go
    test -f "$payload" && test -f "$seam" || exit 1
    printf '\n// Project-owned customization.\n' >> "$seam"
    printf '\n// Local payload change.\n' >> "$payload"
    cp -R . "$src/before"

    "$work/weld" upgrade --dry-run --json > "$src/plan.json"
    diff -qr "$src/before" .
    jq -e --arg payload "$payload" '
      any(.upgraded[]; .name == "http") and
      any(.operations[]; .path == "internal/httpx/client_ip.go") and
      any(.advisories[]; .path == $payload and .reason == "modified")
    ' "$src/plan.json" > /dev/null

    "$work/weld" upgrade --json > "$src/applied.json"
    jq -e --slurp '.[0].operations == .[1].operations' "$src/plan.json" "$src/applied.json" > /dev/null
    cmp "$src/before/$seam" "$seam"
    cmp "$src/before/$payload" "$payload"
    test -s internal/httpx/client_ip.go
    if [[ -f "$src/before/internal/httpx/client_ip.go" ]] && cmp -s "$src/before/internal/httpx/client_ip.go" internal/httpx/client_ip.go; then
      echo 'Expected the unmodified HTTP payload to advance' >&2
      exit 1
    fi
    go build ./...
    go test -count=1 ./...

    # Pending advisories are intentional. They must survive another upgrade
    # without reapplying the plan or silently accepting the local edit.
    cp -R . "$src/after"
    "$work/weld" upgrade --json > "$src/repeat.json"
    diff -qr "$src/after" .
    jq -e --arg payload "$payload" '
      (.operations | length) == 0 and (.upgraded | length) == 0 and
      any(.advisories[]; .path == $payload and .reason == "modified")
    ' "$src/repeat.json" > /dev/null
  )
}

replay v0.5.5 31f847d34c4fede7e4d145a2edbcfc6458056779 internal/httpx/doc.go
replay v0.7.0 7dff327eb94ebb8e9dae02abf7b91f2d7e3572ff internal/httpx/client_ip_test.go
