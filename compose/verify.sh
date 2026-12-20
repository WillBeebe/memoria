#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" compose/test.cjs
"$node" compose/design.cjs
"$node" compose/freeze.cjs
for f in manifest stage-1 stage-2 stage-3; do
    cmp "build/compose/$f.json" "compose/results/$f.json"
done
"$node" compose/prompts.cjs
"$node" compose/follow.cjs
for f in teacher student step1 step2 step3 arrow1 arrow2 arrow3; do
    cp "compose/results/$f.jsonl" build/compose/
done
(
    cd build/compose
    CGO_ENABLED=0 "${GO:-go}" run ../../compose/cmd/rollout --replay
    CGO_ENABLED=0 "${GO:-go}" run ../../compose/cmd/rollout --replay --arrows
    CGO_ENABLED=0 "${GO:-go}" run ../../compose/cmd/score
)
CGO_ENABLED=0 "${GO:-go}" run ./compose/cmd/audit
cmp build/compose/score.json compose/results/score.json
for panel in holdout merge; do
    "$node" compose/recombine.cjs "--$panel"
    for f in arrow1 arrow2 arrow3; do
        cp "compose/results/$panel/$f.jsonl" "build/compose/$panel/"
    done
    (
        cd "build/compose/$panel"
        CGO_ENABLED=0 "${GO:-go}" run ../../../compose/cmd/rollout --replay --arrows
        CGO_ENABLED=0 "${GO:-go}" run ../../../compose/cmd/holdout
    )
    cmp "build/compose/$panel/score.json" "compose/results/$panel/score.json"
done
