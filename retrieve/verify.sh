#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" retrieve/test.cjs
"$node" retrieve/build.cjs
for name in find reason words links compose terms branches combine fields states single; do
    cp "retrieve/results/$name.jsonl" build/retrieve/
done
(
    cd build/retrieve
    scripts=../../retrieve
    "$node" "$scripts/find.cjs"
    "$node" "$scripts/prepare.cjs"
    "$node" "$scripts/reason.cjs"
    CGO_ENABLED=0 "${GO:-go}" run "$scripts/cmd/audit"
    "$node" "$scripts/extra.cjs"
    "$node" "$scripts/write.cjs"
    "$node" "$scripts/query-maps.cjs"
    "$node" "$scripts/reason.cjs" --written
    CGO_ENABLED=0 "${GO:-go}" run "$scripts/cmd/check"
    "$node" "$scripts/extra.cjs" --fresh
    "$node" "$scripts/write.cjs" --fresh
    "$node" "$scripts/query-maps.cjs" --fresh
    "$node" "$scripts/reason.cjs" --fresh
    CGO_ENABLED=0 "${GO:-go}" run "$scripts/cmd/check" --fresh
    "$node" "$scripts/extra.cjs" --last
    "$node" "$scripts/fields.cjs"
    "$node" "$scripts/resolve.cjs"
    "$node" "$scripts/reason.cjs" --fields
    CGO_ENABLED=0 "${GO:-go}" run "$scripts/cmd/fields"
    cmp fields.jsonl single.jsonl
)
for f in score query-score guide-score field-score; do
    cmp "build/retrieve/$f.json" "retrieve/results/$f.json"
done
