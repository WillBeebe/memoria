#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" domains/test.cjs
verify_panel() {
    local out=$1 logs=$2
    shift 2
    for step in panel learn prompts route focus; do
        "$node" "domains/$step.cjs" "$@"
    done
    CGO_ENABLED=0 "${GO:-go}" run ./domains/cmd/score "$@"
    cmp "$out/score.json" "$logs/score.json"
    CGO_ENABLED=0 "${GO:-go}" run ./domains/cmd/focusscore "$@"
    cmp "$out/focus-score.json" "$logs/focus-score.json"
}
verify_panel build/domains domains/results
verify_panel build/domains-new domains/results/new --confirm
