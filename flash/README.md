# Reproduce the reader comparison

Run `make flash` at the repository root with Node 22+ and Python 3.11+. This replays the committed outputs with no network or model calls. It rebuilds the library and previous search panel before testing both readers. The [protocol](protocol.md) separates the strict run from the subsequent extraction check.

## Optional recollection

Work in a clean copy. New responses can differ, especially for a hosted alias. Run `make beam` then `node flash/prompts.cjs`. Keep the local target, index and keys files off both inference hosts. Each input is a content ID and one synthetic question. The local file adds Qwen's non-thinking chat wrapper. The Ada request contains only the plain user text.

- For the local baseline, compile [the unconstrained decoder](../retrieve/decode.cpp) using the [same pinned Qwen3 8B Q8_0 and llama.cpp environment](../docs/handoff.md#reproduce-and-inspect). Run `./decode Qwen3-8B-Q8_0.gguf < local.in > qwen.jsonl` with the generated `build/flash/local.in`. Return the log to `flash/results/`. For the diagnostic run `node flash/extend.cjs`, recompile the same decoder with limit 256 and context 512 per sequence and collect `extended.jsonl` using `build/flash/extend.in`. The exact set of clipped prompts may change. The scorer checks the published set size.
- The hosted test uses Ada's Tencent-managed DeepSeek Flash alias. **Live API usage can incur costs.** Set `ADA_API_KEY` in the environment of an isolated scratch directory containing only `plain.in` and [collect.py](collect.py). Running `python3 collect.py` there queries the provider and resumes an interrupted log in order. Copy the complete `deepseek.jsonl` to `flash/results/`. The published diagnostic assumes the hosted answers all stopped before reaching the limit. The scorer fails on changed stop conditions.
- Run `node flash/compare.cjs` locally to seal the retrieved paths. Run `python3 ../../flash/score.py` inside `build/flash/` to rescore the results. Inspect `score.json` separately from the published fixture. Do not replace reference scores merely to pass the exact replay checks.

The network collector is never called by the Makefile, CI, or the demo.
