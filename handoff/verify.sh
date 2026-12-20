#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" handoff/test.cjs
for phase in discovery validation; do
    flags=()
    sub=''
    if [[ $phase == validation ]]; then
        flags=(--validation)
        sub=validation/
    fi
    "$node" handoff/panel.cjs "${flags[@]}"
    "$node" handoff/build.cjs "${flags[@]}"
    "$node" handoff/score.cjs "${flags[@]}"
    for file in manifest.json score.json votes-16.json; do
        cmp "build/handoff/$sub$file" "handoff/results/$sub$file"
    done
    CGO_ENABLED=0 "${GO:-go}" run ./handoff/cmd/audit --all "${flags[@]}"
done
