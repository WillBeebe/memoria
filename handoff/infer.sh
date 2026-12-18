#!/usr/bin/env bash
# Run in a private scratch directory with the pinned llama.cpp checkout and CUDA build.
set -euo pipefail
case "$1" in
  compile)
    g++ -std=c++17 -O2 -Iengine/include -Iengine/ggml/include -Iengine/vendor prefill.cpp \
      -Lbuild/bin -Wl,-rpath,'$ORIGIN/build/bin' -lllama -lggml -o prefill
    exit ;;
  teacher) size=14 ;;
  bare|text) size=8 ;;
  *) exit 2 ;;
esac
model="Qwen3-${size}B-Q8_0.gguf"
sha256sum "$1.in"
./prefill "$model" 8 <"$1.in" >"$1.jsonl"
test "$(wc -l <"$1.jsonl")" = "$(wc -l <"$1.in")"
sha256sum "$1.jsonl"
