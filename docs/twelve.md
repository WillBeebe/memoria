# Searching twelve paths at once

Memoria can keep twelve alternatives open, update their scores as observations arrive and revisit a branch it set aside. On new starting records with reworded clues, the single-path reader recovered 62/128 routes. Twelve paths alone found 65. With noisy shipment receipts, the same twelve-path search found **108/128**. Across three starts for each route, **308/384** attempts got all three addresses and all three predicted states right.

[Try the reader](../beam/README.md) · [Frozen protocol](../beam/protocol.md) · [Recorded metrics](../beam/results/summary.json) · [Fari priority queue](../beam/frontier.fari)

[When to widen a narrow search](../beam/conditional/README.md) · [How many linked facts fit a read budget?](../reach/README.md)

## One decision, step by step

Root 1 asks for an animal sheared for wool, a palm fruit and an orchestral brass instrument with a telescoping tube. The goal is to trace a shipment upstream.

- The single best address led to cards 3762 → 1526 → 2303. A wrong record can lead to a perfectly consistent chain.
- The receipt reports lanes 4, 8 and 4. With a width of three, the first completed leader was 3770 → 1365 → 3400. After two more batches the search recovered **3770 → 1301 → 4024**.
- Width twelve already had the correct answer by the end of the third batch. It opened 36 records, counting repeats. The narrower search used 15 reads including the backtracking.

The search retrieves with a frozen Qwen3 8B. It reuses the earlier 4,096-card [Memoria library](retrieval.md) and the four model decisions for choosing link directions. A new pass scored the full sequence of tokens for each of 16 possible words for every clue. Each record needs three words. The model scores 96 unique prompts, covering 48 concepts in two phrasings. The host uses the scores as a reusable associative index. These are twelve concurrent search branches sharing a single set of weights.

## What helped?

The 64 new starting keys have two directions each. All 320 intended cards are disjoint from the four prior panels. Both phrasings use the same keys, model, receipts and directions. The figures are paired descriptions of this synthetic graph. The 128 searches share vocabulary and each of the three reasoning trials reuses the selected records.

| Search | Original exact / 128 | Reworded exact / 128 | Reworded route among completed candidates / 128 | Mean reworded reads |
|---|---:|---:|---:|---:|
| One path, no recovery | 32 | 62 | 62 | 3.0 |
| Twelve, no receipts | 32 | 65 | 127 | 36.0 |
| Twelve, unrelated receipts | 30 | 63 | 126 | 36.2 |
| Three with receipts | 71 | 108 | 118 | 9.6 |
| Six with receipts | 71 | 108 | 123 | 18.2 |
| Twelve with receipts | 71 | 108 | 127 | 36.0 |

**Evidence mattered more than width.** In the reworded panel the 12-path reader with receipts recovered 46 routes missed by the single-path reader and lost none. Both directions were correct for 46/64 keys. With unrelated receipts, it recovered nine and lost eight. Without receipts it recovered just three. Width twelve preserved nine more correct alternatives than width three but chose the same number correctly.

**What backtracking recovered.** With three paths and reworded clues, 20 searches reopened saved branches, rescuing ten without losing a correct route. With twelve paths, none needed to reopen on that panel. Three reopened with the original wording, without any net improvement. Delaying all receipts to the last stage also produced no extra correct selections at width twelve. A separate [regression test](../beam/test.cjs) forces the correct root to be ranked thirteenth and checks that a twelve-wide search actually goes back and finds it.

| End-to-end attempt | Original / 384 | Reworded / 384 |
|---|---:|---:|
| One path | 88 | 177 |
| Twelve without receipts | 88 | 186 |
| Twelve with receipts | 200 | 308 |
| Correct maps supplied directly | 368 | 368 |

We require every retrieved address and intermediate symbol to be right. The reworded twelve-path endpoint alone matched 323 times. Only 308 satisfied the full test. The 8B used the existing [arrow protocol](composition.md) on anonymous maps after the search was sealed. This checks composition of stored forecasts. The study does not test prediction of random real-world events.

## Where the evidence came from

The earlier graph supplied no independent check on a wrong starting key. We added a **simulated receipt** for this study. Each card gets one of eight random shipping lanes, independent of the wording and model scores. For each stop a separate generator observes the intended lane with probability 7/8 or reports one of the other seven uniformly. Of 384 observations, 43 were wrong. The same observations serve both phrasings. The search sees no correct paths or answer labels.

A receipt is extra information. It cannot be assumed available in other domains. The planner waits until two reads deep to apply the first observation and three reads deep to apply the remaining two. Under this sensor model a matching lane is 49 times as likely as a particular mismatch. In log space each disagreement costs log(49). A contradiction weakens the path without forbidding it. The unrelated control shifts observations to the next starting key, preserving direction.

The reported share normalizes scores only over completed paths. It excludes unexplored branches. On the reworded panel 101/109 selections with a margin of at least two natural-log units were right. On the original wording only 53/72 were right. This post hoc diagnostic is not a calibrated confidence threshold.
