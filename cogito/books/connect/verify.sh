#!/usr/bin/env bash
# Replay the recorded responses locally. An optional library rebuilds every route.
set -euo pipefail
if (( $# > 1 )); then
    echo "usage: $0 [pinned-library-directory]" >&2
    exit 2
fi
if (( $# )); then library=$(cd "$1" && pwd); fi
cd "$(dirname "$0")"
go test ./...
go run ./cmd/score | cmp - results.json
go run ./cmd/score -follow | cmp - follow.json
go run ./cmd/controls -score | cmp - controls.json
go run ./cmd/cards -publish | cmp - cards/room.json
go run ./cmd/cards -score | cmp - cards/results.json
echo 'All recorded responses reproduced the saved scores.'
if (( $# == 0 )); then exit 0; fi
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
go run ./cmd/collect -library "$library" -out "$work/index" | cmp - manifest.json
echo 'Five new writer partitions match the recorded digests.'
go run ./cmd/prepare -queries |
    go run ./cmd/route -shards -library "$library" -index "$work/index" | cmp - partitions.json
echo 'All original searches agree for each writer.'
go run ./cmd/prepare -follow -queries |
    go run ./cmd/route -typed -library "$library" -index "$work/index" | cmp - follow-routes.json
echo 'All follow-up searches agree.'
go run ./cmd/prepare -library "$library" | cmp - support.json
go run ./cmd/prepare -follow -library "$library" | cmp - follow-support.json
go run ./cmd/bridge -library "$library" >/dev/null
echo 'All numeric and authorship references verified against the archive.'
