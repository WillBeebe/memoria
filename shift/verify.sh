#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
go_bin=${GO:-go}
for script in test questions panel stream seal; do
    "$node" "shift/$script.cjs"
done
CGO_ENABLED=0 "$go_bin" run ./shift/cmd/score
"$node" shift/check.cjs
cmp build/shift/score.json shift/results/score.json
