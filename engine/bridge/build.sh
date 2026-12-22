#!/usr/bin/env bash
# Compile an optional host adapter against the two selected checkouts.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
host=$(cd "${NECTERE:-$root/../nectere}" && pwd)
out=${1:-"$root/build/bridge"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export GOWORK=off GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=0
cd "$host"
cp go.mod "$work/bridge.mod"
cp go.sum "$work/bridge.sum"
go mod edit -modfile="$work/bridge.mod" "-replace=github.com/WillBeebe/memoria=$root"
go build -mod=readonly -modfile="$work/bridge.mod" -o "$out/memoria-peer" "$root/engine/bridge/testdata/peer.go"
go build -mod=readonly -o "$out/dag-ctl" ./cmd/dag-ctl
