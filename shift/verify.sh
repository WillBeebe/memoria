#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
for script in test questions panel stream seal; do
    "$node" "shift/$script.cjs"
done
python3 shift/score.py
"$node" shift/check.cjs
cmp build/shift/score.json shift/results/score.json
