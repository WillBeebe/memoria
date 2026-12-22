#!/usr/bin/env bash
# Reconstruct every catalog and every read across both processes without a model.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export GOPROXY=off GOWORK=off GOTOOLCHAIN=local
sha256sum -c panel.sha256
sha256sum -c frozen.sha256
go test ../...
go run ./cmd/organize -out "$work/frozen"
diff -r frozen "$work/frozen"
../bridge/build.sh "$work/bin"
go run ./cmd/questions <data/questions.json |
    go run ./cmd/run -bin "$work/bin" -out "$work/observed"
diff -r observed "$work/observed"
go run ./cmd/score | cmp - results.json
go run ./cmd/questions <data/questions.json |
    go run ./cmd/run -bin "$work/bin" -demo 1 | cmp - demo.json
echo 'All layouts, 252 Comlink queries, 396 recorded reader calls and grades agree.'
