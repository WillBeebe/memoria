# How many digits should an agent read?

Keep exact counts. Give each reader its own view. The original game has a clear favorite in all 256 cases, so even whole percentages preserve every winner. When a downstream language model needs a prompt, two decimals are a reasonable starting point to test. Measure again for each new domain.

[Reader settings](usage.md#3-choose-a-reader) · [Machine-readable results](../precision/results/summary.json) · [Study design](https://github.com/WillBeebe/catena-docs/blob/main/memoria/experiments.md)

## Six ways to read one snapshot

These are **correct next symbols out of 256**, using frozen Qwen3 checkpoints on one A100. The padded columns show an important control. The prompt keeps the same number of digits, but the extra places contain only zeros after a rounded integer. The Fari predictor alone got 191 right.

| Places | Tokens | 8B | 8B padded | 14B | 14B padded | 8B ms | 14B ms |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 0 | 65 | 156 | 156 | 170 | 170 | 180 | 305 |
| 1 | 71 | 163 | 166 | 169 | 168 | 186 | 327 |
| 2 | 74 | 170 | 168 | 171 | 171 | 195 | 334 |
| 3 | 77 | 171 | 166 | 170 | 166 | 199 | 348 |
| 4 | 80 | 171 | 168 | 175 | 177 | 201 | 352 |
| 5 | 83 | 169 | 169 | 176 | 175 | 222 | 365 |

Moving the 8B from zero to two places gained 14 decisions. Just padding whole percentages gained 12. The paired comparison of real versus padded two-place numbers changed nine choices and gained two correct answers (two-sided p = 0.625). None of the real-versus-padded comparisons established an advantage for the extra information. Equal scores can still hide different mistakes. Moving from whole numbers to five decimals cost 18 prompt tokens, about 28%.

Median times cover eight warmed batches of 32 game prompts per setting, including tensor setup, forward pass and reading the three logits. They exclude tokenization, model loading and network time. The [runner](../precision/run.py) shuffles widths within each batch and restricts the next token to A, B or C. Prompt precision and model parameter precision are separate choices.

### The same 96 cases on a smaller machine

| Model | 0 | 1 | 2 | 3 | 4 | 5 |
|---|---:|---:|---:|---:|---:|---:|
| 8B 4-bit, M4 | 66 | 64 | 73 | 69 | 70 | 70 |
| 8B BF16, A100 | 67 | 66 | 70 | 67 | 66 | 65 |
| 14B BF16, A100 | 68 | 66 | 66 | 65 | 68 | 68 |

The local 8B peaked at 73/96 with two decimals. The 8B’s mean log loss also reached its minimum at two places on each machine’s full run. These comparisons change the engine, device and batch size along with quantization. The data do not isolate a quantization effect. Results reuse the existing synthetic test panel, so selecting a display width here needs confirmation on new histories.

### When the arithmetic really is close

The [stress panel](../precision/panel.cjs) tests 288 synthetic comparisons, 48 per gap from 1 to 0.00001 percentage point. The top two values tie at every display width below the required precision. All six orderings are equally represented. At five places, the 8B chose the leader in 21/48 of the closest cases and the 14B in 29/48. This test measures reading a ranking. It has no stochastic next outcome. Exact comparison in Fari resolves every constructed case. Separating two sampled frequencies says nothing about whether the difference will persist.

## Can a larger model write for a smaller reader?

The [transfer test](../precision/transfer.cjs) reserved 96 reader cases, then counted predictions on the other 160 cases. The sets have disjoint six-symbol histories. The 14B teacher read five-decimal frequencies and wrote a vote per prediction to a separate Fari bank keyed by room and two-symbol suffix. The 8B 4-bit reader received whole percentages of those votes. No answer labels entered the vote file. Both models stayed frozen.

Only 42 cases had matching prior votes. Of those, 36 had just one vote. The table compares those same 42 only.

| Evidence or decision | Correct |
|---|---:|
| 8B without memory | 13 |
| 8B reading uniform vote shares | 9 |
| 8B reading another room’s 14B votes | 14 |
| 8B reading BF16 8B peer votes | 15 |
| 8B reading 14B votes, teacher saw whole percentages | 16 |
| 8B reading 14B votes, teacher saw five places | 17 |
| Direct plurality of those five-place teacher votes | 32 |
| 8B reading observed frequencies, whole percentages | 30 |
| 8B reading observed frequencies, two places | 34 |

The direct vote rule breaks ties alphabetically, including two ties in the 14B five-place arm. The reader gained four over its bare prompt (p = 0.609) and three over wrong-room votes (p = 0.5). The gap between 32 and 17 suggests testing a direct numeric handoff. Vote prompts and observation prompts also differ in wording and sample support. This small comparison does not establish that one teacher can reliably teach an 8B model. Keep measured outcomes authoritative. A useful next experiment would vary support and phrasing independently on fresh data.

## Reproduce

Run `make replay` with Node 22+ and Python 3.11+ from the repository root. It regenerates prompts, verifies the recorded inputs and recomputes the scores. The [scorer](../precision/summarize.py) reports raw counts, agreement with the largest counter, log loss in nats, token counts, median batch time and exploratory two-sided sign flips over 16 room pairs. There is no adjustment for trying multiple widths.

Only to collect **new** inference, use a separate working copy. The optional GPU run downloads two checkpoints and requires an appropriate CUDA environment. Recorded runs used PyTorch 2.8.0+cu128, Transformers 4.56.1 and an A100 80 GB. Revisions and input digests are pinned in [run.py](../precision/run.py). Never upload the answer files.

1. Copy `precision/{bench.sh,fetch.py,run.py,zeros.py}` and `build/precision/jobs.json` into a scratch directory. Run `bash bench.sh` there. Copy the four outputs into `precision/results/` using the names `8b-bf16.jsonl`, `14b-bf16.jsonl`, `8b-bf16-zeros.jsonl` and `14b-bf16-zeros.jsonl`.
2. On Apple silicon use the [pinned 4-bit model and MLX versions](https://github.com/WillBeebe/catena-docs/blob/main/memoria/experiments.md#testing-immediate-transfer). Set MODEL to its absolute directory. Run `python3 precision/run.py mlx8 build/precision/jobs.json precision/results/8b-4bit.jsonl --folder "$MODEL"`.
3. Run `node precision/transfer.cjs` to regenerate a distinct teacher library and prompts. Run `(cd build/precision && HF_HUB_OFFLINE=1 python3 ../../qwen.py "$MODEL")`. Copy `build/precision/build/logits.jsonl` to `precision/results/student.jsonl`.
4. Run `python3 precision/summarize.py` and review `build/precision/summary.json`. Timing and logits can vary between runs. Retain the original comparison for reference.
