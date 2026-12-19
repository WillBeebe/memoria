#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p build
faric=${FARIC:-../fari/games/tell/build/faric}
"$faric" game shared.fari >build/collective.cjs
"$faric" game precision/policy.fari >build/precision.cjs
"$faric" game handoff/votes.fari >build/votes.cjs
"$faric" game compose/route.fari >build/route.cjs
"$faric" game retrieve/search.fari >build/search.cjs
"$faric" game beam/frontier.fari >build/frontier.cjs
"$faric" game trust/trust.fari >build/trust.cjs
"$faric" game shift/recent.fari >build/recent.cjs
"$faric" game curiosity/router.fari >build/curiosity.cjs
"$faric" game budget/budget.fari >build/budget.cjs
"$faric" game renewal/controller.fari >build/renewal.cjs
"$faric" game intrinsic/interest.fari >build/interest.cjs
"$faric" game targeting/rank.fari >build/rank.cjs
"$faric" game adaptive/adapt.fari >build/adapt.cjs
"$faric" game localtrust/domains.fari >build/localtrust.cjs
"$faric" game links/links.fari >build/links.cjs
"$faric" game recall/memory.fari >build/recall.cjs
"$faric" game local/attention.fari >build/attention.cjs
if [[ ${1:-} == --update ]]; then
    cp build/collective.cjs build/precision.cjs build/votes.cjs build/route.cjs build/search.cjs build/frontier.cjs build/trust.cjs build/recent.cjs build/curiosity.cjs build/budget.cjs build/renewal.cjs build/interest.cjs build/rank.cjs build/adapt.cjs build/localtrust.cjs build/links.cjs build/recall.cjs build/attention.cjs runtime/
fi
cmp runtime/collective.cjs build/collective.cjs
cmp runtime/precision.cjs build/precision.cjs
cmp runtime/votes.cjs build/votes.cjs
cmp runtime/route.cjs build/route.cjs
cmp runtime/search.cjs build/search.cjs
cmp runtime/frontier.cjs build/frontier.cjs
cmp runtime/trust.cjs build/trust.cjs
cmp runtime/recent.cjs build/recent.cjs
cmp runtime/curiosity.cjs build/curiosity.cjs
cmp runtime/budget.cjs build/budget.cjs
cmp runtime/renewal.cjs build/renewal.cjs
cmp runtime/interest.cjs build/interest.cjs
cmp runtime/rank.cjs build/rank.cjs
cmp runtime/adapt.cjs build/adapt.cjs
cmp runtime/localtrust.cjs build/localtrust.cjs
cmp runtime/links.cjs build/links.cjs
cmp runtime/recall.cjs build/recall.cjs
cmp runtime/attention.cjs build/attention.cjs
