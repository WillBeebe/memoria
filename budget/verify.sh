#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" budget/test.cjs
"$node" curiosity/prompts.cjs
if [[ ${1:-} != --fitted ]]; then
    "$node" budget/train.cjs
fi
cmp build/budget/model.json budget/results/model.json
"$node" budget/evaluate.cjs
python3 budget/score.py
cmp build/budget/score.json budget/results/score.json
"$node" budget/follow.cjs
python3 budget/follow.py
cmp build/budget/follow.json budget/results/follow.json
