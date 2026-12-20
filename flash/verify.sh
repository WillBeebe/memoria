#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" flash/prompts.cjs
"$node" flash/extend.cjs
"$node" flash/compare.cjs
(cd build/flash && CGO_ENABLED=0 "${GO:-go}" run ../../flash/cmd/score)
cmp build/flash/score.json flash/results/score.json
