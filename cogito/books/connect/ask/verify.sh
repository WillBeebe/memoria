#!/usr/bin/env bash
# An optional library and index repeat the searches without a model.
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
sha256sum -c ask/validation-policy.sha256
go test ./ask/...
go run ./ask/cmd/score | cmp - ask/results.json
go run ./ask/cmd/score -large | cmp - ask/large-results.json
go run ./ask/cmd/score -fields | cmp - ask/fields-results.json
go run ./ask/cmd/score -large -fields | cmp - ask/large-fields-results.json
go run ./ask/cmd/score -aliases | cmp - ask/alias-fields-results.json
go run ./ask/cmd/score -validation | cmp - ask/validation-results.json
go run ./ask/cmd/score -validation -aliases | cmp - ask/alias-validation-results.json
echo 'All seven recorded runs agree.'
if (( $# == 0 )); then exit 0; fi
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
go build -o "$work/router" ./ask/cmd/route
for prefix in '' large- fields- large-fields- alias-fields- validation- alias-validation-; do
    flags=()
    if [[ $prefix == alias-* ]]; then flags=(-aliases); fi
    "$work/router" -library "$lib" -index "$index" "${flags[@]}" <"ask/${prefix#alias-}plans.jsonl" |
        cmp - "ask/${prefix}routes.json"
    echo "Verified ask/${prefix}routes.json"
done
go run ./ask/cmd/support -library "$lib" | cmp - ask/support.json
go run ./ask/cmd/support -library "$lib" -validation | cmp - ask/validation-support.json
echo 'All 56 new source locations and values verified.'
