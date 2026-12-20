#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" trust/test.cjs
"$node" trust/panel.cjs
"$node" trust/train.cjs
cmp build/trust/ledger.json trust/results/ledger.json
"$node" trust/evaluate.cjs
CGO_ENABLED=0 "${GO:-go}" run ./trust/cmd/score
cmp build/trust/score.json trust/results/score.json
