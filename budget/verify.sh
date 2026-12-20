#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
go_bin=${GO:-go}
"$node" budget/test.cjs
"$node" curiosity/prompts.cjs
if [[ ${1:-} != --fitted ]]; then
    "$node" budget/train.cjs
fi
cmp build/budget/model.json budget/results/model.json
"$node" budget/evaluate.cjs
CGO_ENABLED=0 "$go_bin" run ./budget/cmd/score
cmp build/budget/score.json budget/results/score.json
"$node" budget/follow.cjs
CGO_ENABLED=0 "$go_bin" run ./budget/cmd/follow
cmp build/budget/follow.json budget/results/follow.json
