#!/usr/bin/env bash
# No model calls. With both paths, also repeat the full archive searches.
set -euo pipefail
if (( $# != 0 && $# != 2 )); then
    echo "usage: $0 [library-directory numeric-index-directory]" >&2
    exit 2
fi
if (( $# )); then
    lib=$(cd "$1" && pwd)
    index=$(cd "$2" && pwd)
fi
cd "$(dirname "$0")/.."
sha256sum -c learn/frozen.sha256
sha256sum -c ask/validation-policy.sha256
go test ./learn/... ../../association/... ../../reliability/... ../../../engine/... ./shelf/...
go run ./learn/cmd/train | cmp - learn/training.json
go run ./learn/cmd/train -snapshot | cmp - learn/books.memoria
go run ./learn/cmd/train -reader | cmp - learn/reader.memoria
go run ./learn/cmd/score | cmp - learn/results.json
echo 'Verified practice, both snapshots and six comparisons.'
if (( $# == 0 )); then exit 0; fi
go run ./learn/cmd/train -library "$lib" -index "$index" | cmp - learn/practice-routes.json
go run ./learn/cmd/train -extra -library "$lib" -index "$index" | cmp - learn/extra-routes.json
echo 'Verified the restricted searches and 136 practice references.'
go run ./learn/cmd/route -library "$lib" -index "$index" <learn/plans.jsonl | cmp - learn/routes.json
go run ./learn/cmd/support -library "$lib" | cmp - learn/support.json
echo 'Verified the full searches and 70 held-out references.'
