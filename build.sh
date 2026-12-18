#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build
faric=${FARIC:-../fari/games/tell/build/faric}
"$faric" game shared.fari >build/collective.cjs
"$faric" game precision/policy.fari >build/precision.cjs
"$faric" game handoff/votes.fari >build/votes.cjs
"$faric" game compose/route.fari >build/route.cjs
if [[ ${1:-} == --update ]]; then
    cp build/collective.cjs build/precision.cjs build/votes.cjs build/route.cjs runtime/
fi
cmp runtime/collective.cjs build/collective.cjs
cmp runtime/precision.cjs build/precision.cjs
cmp runtime/votes.cjs build/votes.cjs
cmp runtime/route.cjs build/route.cjs
