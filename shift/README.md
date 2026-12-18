# How quickly does trust move?

A fresh Qwen3 8B reading the latest 16 resolved events per source needed a median of **13 new outcomes to follow a specialty change, seven to redirect after a failure, and 16 to return after recovery**. These are counts of resolved events in the affected topic. No model weights changed. Memoria updated its evidence between decisions.

[Study plan](protocol.md) · [Supplemental switching rule](guard.md) · [All measurements](results/score.json) · [Fari policy](recent.fari) · [Reader and writer](bank.cjs)

## Replay offline

Run from the repository root with Node 22+ and Python 3.11+. No GPU or API key is needed.

```sh
make shift
node shift/query.cjs --network 1 --topic Weather --phase rotate --elapsed 13
node shift/query.cjs --network 1 --topic Delivery --phase fail --elapsed 7
node shift/query.cjs --network 1 --topic Equipment --phase recover --elapsed 16
```

Use networks 1–12 and elapsed counts 0–23. Use `--phase stable` for an unchanged network. The query loads a starting snapshot, applies earlier grades and shows the evidence the reader had just before that decision. Run `make verify` with the [pinned compiler](../README.md) to generate `build/Shift.html`.

## Reading the results

Each of 12 simulated networks contributes three topic streams. A redirect requires **three consecutive choices of the best source since the change**. The first choice has zero new grades, so the third can arrive after two. The reported median is the first elapsed count at which at least 18 of all 36 streams reached that criterion. Unreached streams stay in the denominator. Each phase has 24 decisions with 0–23 new outcomes visible. A dash means fewer than half reached the criterion by the last decision.

| Reader and evidence | Rotation lag | Failure lag | Recovery lag | Stable false redirects |
|---|---:|---:|---:|---:|
| Qwen, lifetime | — | — | 6 | 0/36 |
| Qwen, last 16 | 13 | 7 | 16 | 5/36 |
| Fari, last 4 | 6 | 5 | 6 | 22/36 |
| Fari, last 8 | 8 | 5 | 9 | 16/36 |
| Fari, last 8 with two-win guard | 9 | 8 | 10 | 6/36 |
| Fari, last 16 | 12 | 7 | 16 | 8/36 |
| Fari, last 32 | 21 | 12 | — | 2/36 |

All rows begin with the **same Qwen topic decisions**. Qwen recognized 269/288 distinct questions. The two Qwen rows then use a second, isolated model decision on that topic's record. The Fari rows choose numerically and save the second call. In the stable branch a false redirect is three consecutive choices of the same wrong source. Short windows react quickly and also chase noise. The supplemental guard keeps the incumbent until another source leads it by two wins among eight matched events. Compared with unguarded eight, this cost one to three events of median lag and reduced false redirects from 16 to six streams in this test.

### A streak can reverse

| Qwen, last 16 | Reached by 8 | By 16 | By 23 | Later left at least once | Ended with three correct |
|---|---:|---:|---:|---:|---:|
| Rotation | 3/36 | 25/36 | 33/36 | 24/33 | 16/36 |
| Failure | 22/36 | 32/36 | 33/36 | 24/33 | 21/36 |
| Recovery | 0/36 | 19/36 | 34/36 | 21/34 | 21/36 |

After failure Qwen first chose someone other than the failing specialist after a median of three events. Reaching the best replacement took seven. Restricting the analysis to streams where Qwen had picked the old best on the final preceding decision gave medians of 13, eight and 16 respectively, with 29 eligible streams in each phase.

Lifetime Qwen never reached the new specialist in rotation and reached the generalist on only 10/36 failures. Its apparent six-event recovery includes streams that never properly switched away. Among the 13 streams where it had actually picked the generalist immediately before recovery, only five reached the recovered specialist. Frozen rankings similarly appear to recover immediately because the original assignment returns.

### Did forecasts improve?

| Correct forecasts out of 864 | Stable | Rotation | Failure | Recovery |
|---|---:|---:|---:|---:|
| Qwen, lifetime | 767 | 480 | 288 | 725 |
| Qwen, last 16 | 759 | 669 | 537 | 666 |
| Fari, last 8 | 745 | 711 | 553 | 708 |
| Fari, last 8 with guard | 762 | 678 | 533 | 695 |

Qwen's recent history gained 189 correct forecasts over lifetime through rotation and 249 through failure. It lost eight on the unchanged streams and 59 during recovery. The lag and forecast tables answer different questions. A selected expert can be wrong and another source can get lucky.

## Live integration

Use `adaptive()` to create a bank, or pass a saved snapshot to start a writable copy with its exact counters and ordered tails. A publisher supplies stable topic and source IDs, a per-pair expected observation count and a newly resolved hit (1) or miss (0). The underlying [domain ledger](../trust/bank.cjs) keeps all-time counts. The compiled Fari ring keeps the latest 32 outcomes per topic and source, up to 128 pairs in a bank. All-time totals alone cannot reconstruct their order.

```js
const {adaptive} = require('./shift/bank.cjs')
const bank = adaptive()
const ids = ['north', 'west']
for (let i = 0; i < 8; i++) {
  bank.record('Weather', 'north', i, Number(i < 5))
  bank.record('Weather', 'west', i, Number(i < 7))
}
const published = JSON.stringify(bank.freeze())
const reader = adaptive(JSON.parse(published))
const choice = reader.guarded('Weather', ids, 'north', 8, 2)
console.log(choice.source) // west
console.log(reader.profile('Weather', 'west', 8))
```

Use `choose(topic, ids, width)` for a plain lookup. Widths are 1–32 or `'all'`. The default is 16. Rates use one pseudo-hit and one pseudo-miss. Ties favor the lexicographically first ID. Unknown topics fall back to pooled history, and an entirely cold pool abstains. The caller owns the incumbent for each topic and should persist it alongside the snapshot when using `guarded`. Re-evaluate the guard after a complete round of matched grades. The guard assumes comparable observation opportunities. Rejecting stale counts does not identify duplicate real-world events. The publisher controls event identity and order.

## Scope and audit

The contributors are simulated. The Qwen responses are actual local model outputs. The simulator uses independent binary signals with fixed levels of skill and abrupt changes. A 92% specialist falls to 54% during rotation and another becomes the specialist. In the outage branch specialists drop to 20%, making a 74% generalist the best available. Recovery restores original skill after 24 outage events. All sources submit forecasts on every event and all grades arrive before the next decision. Selective, delayed or absent feedback can slow adaptation. The real-world time to adapt depends on topic frequency and outcome delay. Repeated questions, correlated branches and 12 networks limit generalization.

[Panel generation](panel.cjs) keeps outcomes and current votes local. [Online replay](stream.cjs) warms 64 events per topic, reloads in a fresh bank, scores eight pre-change events, then forks matched histories. Only prior counts and the question reach the source reader. The [Python audit](audit.py) independently reconstructs all 3,744 decision prefixes and prompts, including the rolling scores. [Scoring](score.py) joins sealed choices to truth. [A second implementation](check.cjs) verifies all medians, streaks and forecast totals.

For optional recollection use a clean copy, the [pinned Qwen3 8B Q8_0 setup](../docs/handoff.md#reproduce-and-inspect) and [decoder](../retrieve/decode.cpp). Run `node shift/questions.cjs`, send only `build/shift/topic.in` to the GPU and run `./decode Qwen3-8B-Q8_0.gguf < topic.in > topic.jsonl`. Put the log under `shift/results/`. Run `node shift/panel.cjs` and `node shift/stream.cjs`. Repeat in a new process for `pick.in` and `pick.jsonl`. Identical input strings share one reply. The recorded launches on an RTX 3090 used 288 topic and 7,233 source prompts, greedy decoding and a 20-token limit. The audit pins the published prompt streams. Changed classifications require a separately versioned collection.
