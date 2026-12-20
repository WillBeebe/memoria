#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" beam/test.cjs
"$node" retrieve/build.cjs
(
    cd build/retrieve
    "$node" ../../retrieve/extra.cjs
    "$node" ../../retrieve/extra.cjs --fresh
    "$node" ../../retrieve/extra.cjs --last
    "$node" ../../retrieve/fields.cjs
)
"$node" beam/prompts.cjs
"$node" beam/panel.cjs
"$node" beam/run.cjs
"$node" beam/maps.cjs
cp beam/results/arrows.jsonl build/beam/
(
    cd build/beam
    "$node" ../../retrieve/reason.cjs --beam
    CGO_ENABLED=0 "${GO:-go}" run ../../beam/cmd/audit
)
cmp build/beam/summary.json beam/results/summary.json
