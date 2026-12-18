#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build
faric=${FARIC:-../fari/games/tell/build/faric}
"$faric" game shared.fari >build/collective.cjs
"$faric" game precision/policy.fari >build/precision.cjs
if [[ ${1:-} == --update ]]; then
    cp build/collective.cjs build/precision.cjs runtime/
fi
cmp runtime/collective.cjs build/collective.cjs
cmp runtime/precision.cjs build/precision.cjs
