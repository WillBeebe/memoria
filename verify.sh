#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build
if [[ ${1:-} != --replay ]]; then
    bash build.sh
fi
"${NODE:-node}" test.cjs
for phase in pilot confirm; do
    "${NODE:-node}" make-data.cjs "$phase"
    "${NODE:-node}" prompts.cjs
    cmp "results/$phase/manifest.json" build/manifest.json
    cp "results/$phase/logits.jsonl" build/logits.jsonl
    "${NODE:-node}" score.cjs
    CGO_ENABLED=0 "${GO:-go}" run ./cmd/replay -audit "$phase"
    for f in score.json checks.json; do
        cmp "results/$phase/$f" "build/$f"
    done
done
"${NODE:-node}" scale.cjs
cmp build/scale/build/tree.json results/scale/tree.json
cp results/scale/logits.jsonl build/scale/build/logits.jsonl
"${NODE:-node}" scale-score.cjs
cmp build/scale/build/score.json results/scale/score.json
CGO_ENABLED=0 "${GO:-go}" run ./cmd/replay -audit scale
"${NODE:-node}" precision/panel.cjs
CGO_ENABLED=0 "${GO:-go}" run ./precision/cmd/zeros build/precision/jobs.json
"${NODE:-node}" precision/transfer.cjs
CGO_ENABLED=0 "${GO:-go}" run ./precision/cmd/summarize
cmp build/precision/summary.json precision/results/summary.json
bash handoff/verify.sh
bash compose/verify.sh
bash retrieve/verify.sh
bash beam/verify.sh
"${NODE:-node}" beam/conditional/replay.cjs
bash flash/verify.sh
bash trust/verify.sh
bash domains/verify.sh
bash shift/verify.sh
bash curiosity/verify.sh
bash budget/verify.sh
"${NODE:-node}" budget/horizon-test.cjs
"${NODE:-node}" renewal/test.cjs
"${NODE:-node}" intrinsic/test.cjs
"${NODE:-node}" targeting/test.cjs
"${NODE:-node}" adaptive/test.cjs
"${NODE:-node}" localtrust/test.cjs
"${NODE:-node}" links/test.cjs
"${NODE:-node}" recall/test.cjs
"${NODE:-node}" recall/veto-test.cjs
"${NODE:-node}" efficiency/test.cjs
"${NODE:-node}" local/test.cjs
if [[ ${1:-} != --replay ]]; then
    "${NODE:-node}" replay.cjs
    "${NODE:-node}" handoff/view.cjs --validation
    "${NODE:-node}" compose/view.cjs
    "${NODE:-node}" retrieve/view.cjs
    "${NODE:-node}" beam/view.cjs
    "${NODE:-node}" flash/view.cjs
    "${NODE:-node}" trust/view.cjs
    "${NODE:-node}" domains/view.cjs
    "${NODE:-node}" shift/view.cjs
    "${NODE:-node}" curiosity/view.cjs
    "${NODE:-node}" budget/view.cjs
    "${NODE:-node}" budget/horizon-view.cjs
    "${NODE:-node}" renewal/view.cjs
    "${NODE:-node}" intrinsic/view.cjs
    "${NODE:-node}" targeting/view.cjs
    "${NODE:-node}" adaptive/view.cjs
    "${NODE:-node}" localtrust/view.cjs
    "${NODE:-node}" links/view.cjs
    "${NODE:-node}" recall/view.cjs
    "${NODE:-node}" efficiency/view.cjs
    "${NODE:-node}" local/view.cjs
    CGO_ENABLED=0 "${GO:-go}" run ./site/cmd/build
fi
