# Can a reader rediscover a contributor it stopped consulting?

**Yes, if it gives that contributor another chance.** In 256 networks where the usual source stayed reliable, a greedy reader adopted the improved outsider in 75. A fresh Qwen3 8B choosing between the leader and the least recently consulted alternative reached 114 when shown how old the alternative’s evidence was. A scheduled Fari trial every eight consultations reached 253.

The price of checking is visible when nothing changes. Those trials cost about five percentage points of forecast accuracy in the stable networks. They also led to temporary false starts.

[Plan frozen before inference](protocol.md) · [Timing and preference checks](followup.md) · [First scores](results/score.json) · [Second scores](results/repeat.json) · [Recorded Qwen replies](results/policy.jsonl)

## Try it offline

From the repository root, use Node 22+ and Python 3.11+ and run `make curiosity`. To generate the interactive comparison in `build/Curiosity.html`, run `make verify` with the [pinned compiler](../README.md). Neither path calls a model or network service.

Use the [Fari router](router.fari) through [the Node adapter](reader.cjs). Create one bank per topic with four stable IDs. Every round opens a single ticket. Only the same ticket can resolve the round, with one verified binary grade for its selected source. The first 64 rounds visit each source 16 times in turn. Afterwards the router ranks sources by hits in each one's last eight consultations, breaking ties by sorted ID.

```js
const {reader} = require('./curiosity/reader.cjs')
const options = {sources:['north','east','south','west'], policy:'trial8'}
const live = reader(options)
const ticket = live.open()
// Ask only ticket.source. Once its forecast is independently resolved:
live.resolve(ticket, 1) // 1 for right, 0 for wrong
const saved = JSON.stringify(live.freeze())
const fresh = reader({...options, snapshot:JSON.parse(saved)})
console.log(fresh.scores())
```

Persist a checkpoint between resolved rounds. The snapshot contains the clock, each source’s eight-bit history, its last consultation, and any remaining follow-up visits. A snapshot is a copy. It does not lock the publisher. Only a single writer should advance each stream. An unresolved ticket prevents a new choice and a checkpoint. Do not grade a timeout as incorrect unless the application defines it that way.

* `greedy` takes the highest score. `revisit8` checks the oldest alternative once every eight consultations.
* `trial8` and `trial16` schedule a visit every eight or 16 consultations. A correct forecast earns the same contender another try, up to three consultations in all. A miss stops the trial. `refresh8` permits up to eight in a row.
* `qwen` and `noAge` use a synchronous `select({turn,best,other,bucket})` callback returning true to consult the alternative. The counts are out of eight. Age buckets cover 1–3, 4–7, 8–15, 16–31 and 32+ rounds. The control receives −1. The experiment's [adapter](run.cjs) maps these observations to isolated model responses. Fari determines the two candidates. The model makes the choice.

## What the reader knew

In each network, four synthetic sources started with success probabilities 78%, 55%, 58% and 38%, randomly assigned to IDs. Each policy got 64 individual consultations and made 24 more choices before the hidden change. The three futures inherited the same state for that policy. The first future kept all skills fixed. The second raised only the weakest source to 94%. The third also cut the incumbent from 78% to 40%. Each future lasted 96 decisions.

The environment generates only the grade for the selected ID and round. A reproducible draw couples matching decisions across policies. Current outcomes, role assignments, phase names and unconsulted grades never enter the reader. An [independent Python replay](score.py) reconstructs each action before checking its grade. The stable and silent-improvement paths must be identical through the first attempt to consult the improved ID. If that attempt never occurs, the entire paths must be identical.

Qwen3 8B Q8_0 ran on a local RTX 3090 in a fresh process. We collected all 540 possible questions across reachable score pairs, age conditions and both option orders, including the control without age. The 540 replies were valid single letters. During simulation, identical observations reuse their recorded replies. The model receives a summary of its own selected feedback. This measures a fixed model decision rule interacting with changing memory. It does not represent independent model launches per round, open-ended reasoning about expertise or weight updates.

## Quiet improvement with an unchanged incumbent

Adoption requires choosing the previously weak source at least five times in a trailing eight-round block, starting after eight post-change choices. Median lag is the number of already resolved decisions at the first such choice for 50% of all networks. A dash means fewer than half adopted by the end. **Preferred at end** requires five of the final eight choices to select that source while it also led the scores before each of those decisions.

| Policy | Tried | Adopted | Median lag | Preferred at end | Forecast accuracy |
|---|---:|---:|---:|---:|---:|
| Greedy | 76 | 75 | — | 75 | 77.6% |
| Qwen without age | 97 | 80 | — | 80 | 77.9% |
| Qwen with age | 136 | 114 | — | 112 | 78.8% |
| One visit every 8 | 256 | 191 | 60 | 189 | 80.2% |
| Trial every 8 | 256 | 253 | 28 | 214 | 82.6% |
| Trial every 16 | 256 | 232 | 50 | 209 | 82.0% |
| Up to 8 visits every 8 | 256 | 256 | 12 | 141 | 82.2% |

A long forced trial can satisfy the adoption criterion by itself. The ending preference check makes that distinction visible. Among the 128 trial-every-eight networks that had ignored the target for the final 12 pre-change decisions, all 128 adopted it. Greedy adopted it in 58 of 231 comparable cases. Those subsets differ by policy and are descriptive.

## Changing when the improvement happened

The first experiment changed at round index 88, coinciding with a scheduled visit every eight. The follow-up used 256 new networks and balanced the hidden change across all 16 offsets. The same cold Qwen response table was reused. Counts below are out of 256, and each accuracy uses 24,576 decisions.

| Policy | Quiet adoption | Median lag | Preferred at end | Quiet accuracy | Stable accuracy | Swap accuracy |
|---|---:|---:|---:|---:|---:|---:|
| Greedy | 67 | — | 67 | 78.0% | 72.8% | 72.6% |
| Qwen with age | 113 | — | 113 | 79.8% | 72.2% | 75.1% |
| Trial every 8 | 255 | 35 | 228 | 81.2% | 67.2% | 78.6% |
| Trial every 16 | 225 | 42 | 214 | 82.4% | 69.4% | 80.9% |

With no improvement, the eight-round trial briefly adopted the weak source in 35 networks and preferred it at the end in seven. When both sources changed, it adopted the new leader in all 256. With the longer interval it adopted the new leader in 254. The 16-round interval had better forecast accuracy in all three follow-up scenarios, while the eight-round interval rediscovered more quiet gains. The best interval depends on the cost of a wrong forecast and how quickly skills change.

The JSON reports include paired differences against greedy, with 2,000 bootstrap draws over networks. Events within a network are dependent. This benchmark assumes immediate binary feedback and a large, abrupt improvement. It does not cover delayed or missing outcomes, changing topic mix or unobserved differences in task difficulty.

## Optional live collection

Use the [pinned Qwen setup](../docs/handoff.md#reproduce-and-inspect) and [decoder](../retrieve/decode.cpp). In a scratch checkout, run `node curiosity/prompts.cjs` and send only `build/curiosity/policy.in` to the model host. Run `./decode Qwen3-8B-Q8_0.gguf < policy.in > policy.jsonl` with the default isolated greedy sequences, non-thinking wrapper and 20-token limit. Put the resulting log under `curiosity/results/` in the scratch copy. Run `node curiosity/run.cjs` then `python3 curiosity/score.py`. Repeat those two commands with `--repeat`. The normal verification path pins the published results and never initiates inference.
