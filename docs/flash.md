# DeepSeek Flash and Qwen3 8B on the same memory graph

**DeepSeek Flash found every intended route when Memoria ignored the simulated shipment receipts.** With receipts the controller selected 109/128 routes correctly. This happened with both phrasings. Every missed search involved at least one false receipt. The correct path was present among the finalists in all 128 searches.

[Protocol](../flash/protocol.md) · [Offline replay and recollection](../flash/README.md) · [Scored results](../flash/results/score.json) · [Hosted answers](../flash/results/deepseek.jsonl)

## Which model ran?

The pinned V4 Flash endpoints returned billing errors. We used Ada's `tencent/deepseek/deepseek-flash` route. [Tencent's model guide](https://cloud.tencent.cn/document/product/1823/132248) associates that alias with DeepSeek V4.1 Flash releases. The responses identified the provider and alias without attesting a particular snapshot. We used a local Qwen3 8B Q8_0 baseline on an RTX 3090. The experiment cannot isolate model size from training, serving or chat template differences.

## How the 12-path controller performed

Each wording has 64 roots and two directions per root. A successful search recovers the three intended cards in order out of a 4,096-card synthetic library. End-to-end scoring repeats each path from three states and requires every address and generated state to be correct. These rows reuse a small number of model responses.

| Reworded clues | Qwen strict | DeepSeek strict | Qwen follow-up | DeepSeek follow-up |
|---|---:|---:|---:|---:|
| One path, first ranked term | 12/128 | 128/128 | 62/128 | 128/128 |
| Twelve paths without receipts | 13/128 | 128/128 | 62/128 | 128/128 |
| Twelve paths with receipts | 22/128 | 109/128 | 101/128 | 109/128 |
| Both directions with receipts | 0/64 | 48/64 | 42/64 | 48/64 |
| End to end with receipts | 30/384 | 327/384 | 303/384 | 327/384 |

The preselected primary measure was strict end-to-end success on the reworded panel. For the original wording the same strict scores were 24/384 and 327/384. In the more permissive follow-up they were 234/384 and 327/384. On the reworded follow-up, 97 routes were right for both, 12 for Flash alone, four for Qwen alone and 15 for neither.

## Why the gap changed

- **Matching words.** In isolation Flash returned all 96 correct names and ranked the correct noun first 96 times. Qwen returned 85 and ranked 86 first. The target appeared among Qwen's first three names on 95/96 questions. Only 86 Flash and 70 Qwen rankings included three distinct valid names.
- **Format.** Both readers saw the same 277 plain user prompts in separate contexts with a 20-token output limit. Flash returned four valid direction letters and 81 correct four-symbol chains. Qwen supplied two valid letters and 42 valid chains. All 42 were correct. Its two other letters had explanations attached, so the strict reader discarded those branches. Reusing four link prompts amplifies this failure.
- **Diagnostic follow-up.** We allowed 256 tokens on the 28 clipped Qwen responses and extracted a leading direction letter and the first valid four-symbol route from longer replies. This gave credit even if extra steps followed. Under that rule Qwen also got 81/81 chains correct. All 277 Flash responses had already stopped within the original budget. This follow-up changes the scoring and output budget. It is a check on formatting sensitivity rather than a second independent trial.

## Why a correct route lost

The API did not expose full noun likelihoods. We collected three ranked words from each reader and assigned each available word a fixed weight of 16, 4 or 1. A receipt mismatch divides path support by 49 under the [original noise model](twelve.md). Thus a single false receipt can outweigh a strong first choice. These are controller weights, not model confidence estimates.

In 87 searches all three receipts matched the intended route. Flash recovered all 87. Of its 19 misses, 17 had one bad receipt and two had two. With the receipts shifted to unrelated keys, Flash found only 10/128 reworded routes. In the permissive Qwen comparison, adding receipts to twelve-path search rescued 44 reworded routes and lost five. The same policy helped one reader and hurt the other.

The [earlier Qwen run](twelve.md) used token likelihoods and constrained intermediate responses. This test reran Qwen with the same text interface as Flash. The old and new numbers answer different questions. This small repeated vocabulary and finite set of maps cannot establish a general reasoning advantage or a speed ranking.
