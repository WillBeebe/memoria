#!/usr/bin/env bash
set -euo pipefail
g++ -O2 -std=c++17 -Iengine/include -Iengine/ggml/include -Iengine/vendor beam/likelihood.cpp \
  -Lbuild/bin -Wl,-rpath,'$ORIGIN/build/bin' -lllama -lggml -o likelihood
