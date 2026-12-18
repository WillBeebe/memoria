#!/usr/bin/env bash
# Optional recollection. Run in a private inference directory, with no labels.
set -euo pipefail
case "${1:-}" in
  compile)
    g++ -O2 -std=c++17 -Iengine/include -Iengine/ggml/include -Iengine/vendor prefill.cpp \
      -Lbuild/bin -Wl,-rpath,'$ORIGIN/build/bin' -lllama -lggml -o reader
    ;;
  teacher)
    ./reader Qwen3-14B-Q8_0.gguf 8 < teacher.in > teacher.jsonl
    test "$(wc -l < teacher.jsonl)" -eq 3456
    sha256sum teacher.in teacher.jsonl
    ;;
  student)
    ./reader Qwen3-8B-Q8_0.gguf 8 < student.in > student.jsonl
    test "$(wc -l <student.in)" -eq "$(wc -l <student.jsonl)"
    python3 rollout.py --run
    python3 rollout.py --run --arrows
    sha256sum student.in student.jsonl step*.jsonl arrow*.jsonl
    ;;
  *) echo 'Usage: bash infer.sh compile|teacher|student' >&2; exit 2 ;;
esac
