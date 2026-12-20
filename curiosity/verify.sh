#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
go_bin=${GO:-go}
"$node" curiosity/test.cjs
"$node" curiosity/prompts.cjs
"$node" curiosity/run.cjs
"$node" curiosity/run.cjs --repeat
CGO_ENABLED=0 "$go_bin" run ./curiosity/cmd/score
CGO_ENABLED=0 "$go_bin" run ./curiosity/cmd/score --repeat
for result in score repeat; do
    cmp "build/curiosity/$result.json" "curiosity/results/$result.json"
done
