# When should a narrow search widen?

Run `make conditional` at the repository root. This offline follow-up uses the [original graph and scoring protocol](../protocol.md), 4,096 cards and recorded Qwen3 8B scores. The replay checks the archived search traces and all 30 rows of [results.csv](results.csv). It loads the answer key only after fixing all searches.

Start with one read per round. After the three required rounds, allow up to three more to revisit promising prefixes. If a retained prefix can still tie or beat the winner, restart once at width three and use that result. This **conditional** policy charges both runs in full, up to 24 reads and 12 sequential rounds per query. A fixed search stops after the first three single reads. Widths one, three and twelve all permit the same three extra rounds.

## Simulated receipts from the intended route

Each row covers 64 roots in both directions. Exact means all three addresses in order. Coverage counts searches that completed the intended path at least once across all attempts. Rounds and reads are totals, including repeated reads.

| Clues | Width | Exact / 128 | Covered / 128 | Reads | Sequential rounds |
|---|---|---:|---:|---:|---:|
| Original | Twelve | 71 | 97 | 4,614 | 387 |
| Original | Three | 71 | 78 | 1,309 | 453 |
| Original | Conditional | 71 | 75 | 1,174 | 818 |
| Reworded | Twelve | 108 | 127 | 4,608 | 384 |
| Reworded | Three | 108 | 118 | 1,235 | 415 |
| Reworded | Conditional | 108 | 114 | 881 | 668 |

With reworded clues, 27 searches restarted. Conditional search chose the same routes as width twelve with 80.9% fewer reads, at the cost of more sequential rounds and fewer correct alternatives available for later review. With the original clues, 45 restarted and one wrong route differed. Four searches still had competitive prefixes after the restart.

## What limits the result?

Each simulated receipt reports the correct shipping lane with probability 7/8. Without receipts, conditional search got 65 reworded routes right. With receipts shifted to the next root it got 63 and restarted 80 times, spending 1,754 reads to match the 63 successes of width three at 1,491 reads. Expansion depends on useful evidence.

The two wordings reuse the same roots and rankings come from a small vocabulary. A resolved search can still be wrong because the bound only covers retained candidates. This exploratory replay measures record access and sequential work. It leaves wall time, language model reasoning, token costs and open-domain book recall unmeasured.
