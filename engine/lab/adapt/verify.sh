#!/usr/bin/env bash
# Reconstruct both wordings from frozen model receipts across both processes.
set -euo pipefail
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export GOPROXY=off GOWORK=off GOTOOLCHAIN=local
for manifest in inputs trained observed paraphrase/trained paraphrase/test paraphrase/observed; do
    sha256sum -c "$manifest.sha256"
done
go test ../../...
go run ./cmd/setup -out "$work/initial"
diff -r initial "$work/initial"
../../bridge/build.sh "$work/bin"
for source in data paraphrase; do
    prefix=""
    flags=()
    if [[ $source == paraphrase ]]; then
        prefix="paraphrase/"
        flags=(-paraphrase)
    fi
    go run ./cmd/train -bin "$work/bin" -practice "$source/practice.json" -out "$work/train-$source"
    diff -r "${prefix}trained" "$work/train-$source"
    go run ./cmd/questions <"$source/probes.json" |
        go run ./cmd/ask -trained "$work/train-$source" -bin "$work/bin" \
            -replay "${prefix}observed/calls.json" -out "$work/run-$source"
    diff -r "${prefix}observed" "$work/run-$source"
    go run ./cmd/score "${flags[@]}" | cmp - "${prefix}results.json"
done
(
    cd challenge
    sha256sum -c inputs.sha256
    sha256sum -c extended.sha256
    sha256sum -c observed.sha256
    go run ./cmd/extend -out "$work/extended"
    diff -r extended "$work/extended"
    go run ../cmd/questions -single <data/probes.json |
        go run ./cmd/ask -bin "$work/bin" -extended "$work/extended" -out "$work/new"
    diff -r observed "$work/new"
)
go run ./cmd/score -challenge | cmp - challenge/results.json
echo 'All three trials agree across 1,072 Comlink queries, 1,056 reader calls and all grades.'
