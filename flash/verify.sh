#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" flash/prompts.cjs
"$node" flash/extend.cjs
"$node" flash/compare.cjs
(cd build/flash && python3 ../../flash/score.py)
cmp build/flash/score.json flash/results/score.json
