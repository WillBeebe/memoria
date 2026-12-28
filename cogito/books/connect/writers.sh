#!/usr/bin/env bash
# Use a new directory to avoid mixing different runs.
set -euo pipefail
if (( $# < 1 || $# > 2 )); then echo "usage: $0 new-output-directory [-initial]" >&2; exit 2; fi
mkdir "$1"
dest=$(cd "$1" && pwd)
shift
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
go build -o "$work/reader" ./cmd/reader
go build -o "$work/cards" ./cmd/cards
pids=()
for i in {0..4}; do
    "$work/cards" -writer "$i" "$@" | "$work/reader" > "$dest/writer-$i.jsonl" &
    pids+=("$!")
done
status=0
for pid in "${pids[@]}"; do wait "$pid" || status=1; done
exit "$status"
