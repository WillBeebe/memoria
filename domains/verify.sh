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
    for step in score focus-score; do
        python3 "domains/$step.py" "$@"
        cmp "$out/$step.json" "$logs/$step.json"
    done
}
verify_panel build/domains domains/results
verify_panel build/domains-new domains/results/new --confirm
