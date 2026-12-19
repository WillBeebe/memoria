#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
node=${NODE:-node}
"$node" curiosity/test.cjs
"$node" curiosity/prompts.cjs
"$node" curiosity/run.cjs
"$node" curiosity/run.cjs --repeat
python3 curiosity/score.py
python3 curiosity/score.py --repeat
for result in score repeat; do
    cmp "build/curiosity/$result.json" "curiosity/results/$result.json"
done
