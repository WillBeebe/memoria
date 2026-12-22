#!/usr/bin/env bash
# Exercise local Nectere and Cogitamus without adding them to Memoria's go.mod.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
nectere=$(cd "${NECTERE:-$root/../nectere}" && pwd)
cogitamus=$(cd "${COGITAMUS:-$root/../cogitamus}" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export GOWORK=off GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=0
cd "$work"
printf 'module local.test/memoria-graph\n\ngo 1.26.0\n' > go.mod
go mod edit \
    -require=github.com/WillBeebe/memoria@v0.0.0 \
    -require=github.com/WillBeebe/cogitamus@v0.0.0 \
    -require=github.com/WillBeebe/nectere/v2@v2.0.0 \
    "-replace=github.com/WillBeebe/memoria=$root" \
    "-replace=github.com/WillBeebe/cogitamus=$cogitamus" \
    "-replace=github.com/WillBeebe/nectere/v2=$nectere"
if [[ ${1-} == --learned ]]; then
    go run -mod=mod "$root/cogito/bridge/testdata/discovered.go" \
        "$cogitamus/lab/vinyl/induction/graph.json"
else
    go run -mod=mod "$root/cogito/bridge/testdata/host.go" \
        "$cogitamus/lab/vinyl/position/score/memoria"
fi
