# A numeric handoff from 14B to 8B

A fresh 8B with the adjusted handoff got **828/1,152** next-symbol forecasts right in 32 new rooms. A direct lookup of 14B votes got **824**. The student changed just four decisions in two contexts. Every change helped here, but the difference is too small to conclude that the student reliably adds value (two-sided room-pair sign flip p = 0.5).

The practical result is that a new agent can use a compact external library immediately. The 8B weights stayed frozen. The strongest simple alternative was already available to the teacher. Counting the underlying observations got 828 right with lower log loss than either model-based system.

[Design](../handoff/protocol.md) · [Fari code](../handoff/votes.fari) · [Discovery scores](../handoff/results/score.json) · [Validation scores](../handoff/results/validation/score.json) · [Downloadable vote bank](../handoff/results/validation/votes-16.json)

## What changed

The [pilot](precision.md#can-a-larger-model-write-for-a-smaller-reader) had 160 teacher predictions. Only 42 of 96 student decisions had matching evidence. This run built **two independent 4,608-vote libraries**. Each has 32 rooms, nine suffixes per room and 16 predictions per suffix. Every decision is covered. The validation snapshot is 2,703 bytes, including its schema and source digest. It stores aggregated hard votes. The raw logits, evidence, evaluation keys and manifests live separately.

Qwen3 14B Q8_0 read each six-symbol training history with the frequencies of 12 freshly drawn outcomes for its room and suffix. It produced a constrained A/B/C choice. Each room had a 75% favorite for each suffix, with the other symbols equally likely. The library never receives test outcomes. Each panel contains 55,296 training observations. There are 9,216 teacher forecasts across both panels.

Qwen3 8B Q8_0 ran in a new process with no chat history or previous attention state. The numeric path needs only its three next-token scores. The same 44-token prompt can serve any room for a given history. The library lookup happens outside the model. All 288 distinct bare prompts produced identical logits on both fresh launches. Each is scored in four rooms. The 1,152 decisions are correlated.

## What each reader scored

| Reader | Discovery | New rooms | New-room log loss |
|---|---:|---:|---:|
| 8B alone | 365 | 337 | 3.259 |
| 8B reading teacher votes as percentages | 536 | — | — |
| 8B with original numeric rule | 459 | 433 | 2.247 |
| 8B with adjusted rule, wrong room | 365 | 412 | 1.782 |
| 8B with adjusted rule, correct room | 867 | **828** | 0.884 |
| 14B vote plurality alone | 867 | 824 | 0.879 |
| Observed counts alone | 867 | **828** | **0.795** |

Each accuracy column is out of 1,152. Log loss is in nats, lower is better. On discovery the text arm used 75,876 total input tokens against 50,688 for bare or numeric, counting every decision before prompt reuse. It beat the original numeric rule. We reserved the second panel for numeric validation and did not rerun that text arm.

For letter k, the unnormalized weight is `exp((z[k] − max(z)) / T) × (votes[k] + 1)`. Normalize the three weights and choose the first highest. A uniform or empty bank leaves the student's ranking unchanged. Direct lookup uses the same smoothing with equal student scores. Alphabetical tie breaking applies to this benchmark. The observation CLI still abstains on ties.

The original rule set T to 1. It improved over the bare student by 96 decisions in validation. It frequently overruled good evidence. On discovery, temperatures 1, 2, 4, 8, 16 and 32 scored 459, 660, 863, 867, 867 and 867. We froze the smallest best value, **T = 8**, before the second run. This flattens the student's scores and lets the library dominate. The library contributes zero new model input tokens.

## How much library was useful?

| Votes per context | Total votes | Raw numeric | Adjusted numeric | Direct votes | Observed counts |
|---:|---:|---:|---:|---:|---:|
| 1 | 288 | 343 | 628 | 781 | 824 |
| 2 | 576 | 352 | 799 | 796 | 828 |
| 4 | 1,152 | 367 | 808 | 808 | 828 |
| 8 | 2,304 | 390 | 822 | 814 | 828 |
| 16 | 4,608 | 433 | 828 | 824 | 828 |

The rows reuse the same validation outcomes. Doubling from eight to sixteen votes bought six more correct forecasts for the adjusted system, but log loss worsened from 0.839 to 0.884. Votes are predictions and can exaggerate certainty. If observations are available, retain their exact counts.

Two checks matter. First, matching the room at T = 8 gained 416 decisions over the swapped room, and 491 over bare 8B. Both p values are 0.000031 from all 65,536 paired sign assignments across 16 room pairs. Second, rotating the hidden favorite while keeping the bank fixed dropped the adjusted score to **136**, against 393 bare. A stale library can be much worse than an empty one.

This is one stationary synthetic task with repeated suffixes. The new panel uses fresh rules, training samples, labels and rooms with the same held-out history vocabulary. The bare student cannot infer an independent room preference from those letters. There is no demonstrated cross-domain learning or change to model parameters.

## Try one handoff

Run from the Memoria root with Node 22+. The three numbers below are the actual 8B logits for BCCBAA in A, B, C order. The last argument sets the temperature. Try 1 and 8.

```sh
node handoff/reader.cjs handoff/results/validation/votes-16.json \
  5ad24e444aec6ff96310d1a77d0ee8defe61748461b1568aa38ba8489f2d2895 \
  0 BCCBAA 22.998130798339844 19.80826759338379 17.634450912475586 8
```

In room 0 the votes are 0, 1 and 15. The student alone prefers A. With T = 8 the system assigns C about 77.75% and picks it. The observed result was C. The CLI takes raw scores, never a transcript or answer label. Omit the final argument to use T = 1. Keep this vote bank separate from `share.cjs publish`, which records observed events.

## Reproduce and inspect

Run `make handoff` to regenerate both panels, replay the recorded logits, compare the snapshots and scores byte for byte and run the independent [Python audit](../handoff/audit.py). No inference or credentials are required. [Full verification](../README.md#reproduce-the-experiments) also regenerates the checked-in Fari module and builds the interactive chart at `build/Handoff.html`. The generated manifests bind the prompt and logit files to the snapshots through SHA-256. These hashes detect accidental changes, not dishonest contributors.

To collect new logits use an isolated scratch directory with the pinned [llama.cpp source](https://github.com/ggml-org/llama.cpp/tree/56f3ebf38ea5757447e7ea167cda15e1eebf9601) as `engine/` and a CUDA shared build in `build/`. Recorded runs used an RTX 3090, eight disjoint sequences per batch and a cleared KV cache between batches. Place the official [14B](https://huggingface.co/Qwen/Qwen3-14B-GGUF/tree/530227a7d994db8eca5ab5ced2fb692b614357fd) and [8B](https://huggingface.co/Qwen/Qwen3-8B-GGUF/tree/7c41481f57cb95916b40956ab2f0b139b296d974) Q8_0 files there. Their verified SHA-256 digests are `a0dfe649137410b7d82f06a209240508e218f32f5b6fd81b69d6932160cfcd9d` and `408b955510e196121c1c375201744783b5c9a43c7956d73fc78df54c66e883d6`.

1. In a working copy, run `node handoff/panel.cjs` for discovery, then repeat the process with `--validation` for the new rooms. Transfer only the generated `teacher.in` and `bare.in`, [prefill.cpp](../handoff/prefill.cpp) and [infer.sh](../handoff/infer.sh) to the inference directory. The answer key stays local.
2. There, run `bash infer.sh compile`, `bash infer.sh teacher`, then `bash infer.sh bare`. Copy the two JSONL files to `handoff/results/` or its `validation/` subdirectory. Run `node handoff/build.cjs` locally with the matching flag. For discovery, run `bash infer.sh text` on the generated `text.in` and bring back `text.jsonl`.
3. For discovery, feed the first 16 lines of each teacher and bare input to `./prefill MODEL 1` to record `unit.jsonl` and `solo.jsonl`, respectively. Single-sequence logits differed slightly but all 32 top picks agreed. For validation, pipe `python3 check-batch.py NAME.in` into `./prefill MODEL 8` and save `NAME-lanes.jsonl` for each model. Replacing the other seven prompts left each fixed lane within 0.0001 per logit.
4. Run `node handoff/score.cjs` and `python3 handoff/audit.py` with the matching flag. Review the generated scores under `build/handoff/`. Preserve recorded data if your backend produces different logits.
