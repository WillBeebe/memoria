#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export HF_HOME=${HF_HOME:-/tmp/hfcache}
GO=${GO:-go}
CGO_ENABLED=0 "$GO" run ./precision/cmd/fetch -out "$HF_HOME/hub"
for size in 8B 14B; do
    CGO_ENABLED=0 "$GO" run ./precision/cmd/run "$size" build/precision/jobs.json "build/precision/$size.jsonl"
done
echo DONE
CGO_ENABLED=0 "$GO" run ./precision/cmd/zeros build/precision/jobs.json
for size in 8B 14B; do
    CGO_ENABLED=0 "$GO" run ./precision/cmd/run "$size" build/precision/zeros.json "build/precision/$size-zeros.jsonl"
done
echo CONTROLS_DONE
