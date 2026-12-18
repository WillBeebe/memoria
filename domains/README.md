# Who should answer?

**A fresh Qwen3 8B learned which source to consult from a small table of past outcomes when it first identified the topic.** On the confirmation set it selected the intended specialist 279 times in 288 cases, compared with 100 times when given the whole table at once. Letting Fari perform the numeric lookup after Qwen named the topic selected 281 specialists and saved a model call.

The expertise is simulated. The Qwen choices are actual model outputs. Each forecast came unchanged from the selected contributor. No current forecast, true topic, hidden role or outcome was shown to the model. No model weights changed.

[First plan](protocol.md) · [Exploratory follow-up](followup.md) · [Confirmation plan](confirm.md) · [First results](results/score.json) · [Confirmation](results/new/score.json) · [Single-row confirmation](results/new/focus-score.json)

## Try the offline reader

Use Node 22+ and Python 3.11+. From the repository root run

```sh
make domains
node domains/query.cjs --confirm --case 1
node domains/query.cjs --case 5 --depth 16
```

Select a case from 1 to 288 and a history depth of 4, 16 or 64. Omit `--confirm` for the first study. Each query restores a frozen bank in a fresh process, uses the recorded topic decision and shows the source scores without loading test labels. The 64-event view includes the model’s own two source choices. Run `make verify` with the [pinned Fari compiler](../README.md) to build `build/Domains.html`.

## Use the trust bank with your own contributors

Keep one ledger per independent pool. Use a stable ID for each contributor and a consistent topic spelling. For each resolved binary forecast, record whether the contributor was right. Keep forecasts out of the outcome stream until independently resolved. The third argument is the current number of observations for that topic and source. A stale update fails.

```js
const {ledger, restore} = require('./trust/bank.cjs')
const writer = ledger()
writer.record('domain.Weather', 'north', 0, 18, 2)
writer.record('domain.Weather', 'west', 0, 12, 8)
writer.record('domain.Delivery', 'north', 0, 9, 11)
writer.record('domain.Delivery', 'west', 0, 19, 1)
const snapshot = JSON.stringify(writer.freeze())

const reader = restore(JSON.parse(snapshot))
const sources = ['north', 'west']
reader.choose('Weather', sources)  // north
reader.choose('Delivery', sources) // west
reader.choose(null, sources)       // west, pooled across topics
reader.profile('Weather', 'north') // hits, total, basis and rate
```

The [Fari policy](../trust/trust.fari) estimates a binary success rate as `(hits + 1) / (observations + 2)`. Missing topic history falls back to that source's pooled domain history. A contributor with no observations is skipped. The reader abstains with `null` if no candidate has evidence. Ties break by source ID. Lane, peer and path counters remain separate. The [bank](../trust/bank.cjs) holds 128 scope and source combinations, including any other trust records in that ledger. Restore a writable copy with `restore(snapshotObject, {resume:true})` and publish a new frozen snapshot for subsequent readers. The caller manages event identity, concurrent writers, topic classification and storage.

## What changed between the two studies?

Each study had 12 networks. Each network had three binary forecasting tasks, a specialist per task and one generalist. The simulator gave each specialist a 92% chance of being right in its own domain and 54% elsewhere. The generalist had 74% accuracy everywhere. Assignments changed across networks. Each domain contributed 64 historical events followed by eight independent test events. The simulated signals contain information about the outcome that the question alone cannot supply.

The first study covered weather, delivery and equipment. We saw a strong preference for the last column, then tried extracting a single row based on Qwen’s own topic choice. Before collecting more replies we froze a confirmation design covering agriculture, electricity and retail. The second study uses new questions, histories and signals. Each new domain has its own calibration data. This tests a reusable method across domains with similar structure. It does not test zero-history transfer or real-world expert quality.

| Method | First specialist | First forecast | Confirmation specialist | Confirmation forecast |
|---|---:|---:|---:|---:|
| Qwen, pooled counts | 18 | 211 | 45 | 202 |
| Qwen, entire table | 76 | 181 | 100 | 208 |
| Qwen, rotated domain rows | 62 | 177 | 43 | 190 |
| Qwen, topic then one row | 263 | 255 | 279 | 251 |
| Qwen topic then Fari | 271 | 255 | 281 | 252 |
| Fari, pooled counts | 16 | 216 | 48 | 200 |
| Fari given the true topic | 288 | 263 | 288 | 259 |
| Generalist alone | 0 | 223 | 0 | 212 |
| Majority, ties predict zero | — | 225 | — | 215 |

Each column is out of 288. A uniform draw selects 72 specialists in expectation. The generalist is often a good forecaster, so selecting more specialists need not improve outcomes. The primary first experiment gained 58 specialist choices over pooled Qwen and lost 30 correct forecasts. Qwen chose D 189 times despite each letter being the specialist exactly 72 times. It returned 18 invalid full-table answers. In the confirmation those figures were 196 and three.

In the confirmation, focusing Qwen on its own predicted row gained 180 specialist choices and lost one against the whole table. Correct forecasts gained 58 and lost 15. The paired differences were **+62.2 percentage points** for specialist selection and **+14.9 points** for forecasts. The respective 95% network bootstrap intervals were +57.3 to +67.4 and +9.4 to +21.9 points. The intervals resample 12 networks 10,000 times, with repeated wording and one simulation design. The comparison includes an extra model call and a shorter table, so it cannot isolate which change helped.

After rotating the letters, whole-table Qwen selected the same valid source on 63 confirmation cases. Single-row Qwen did so on 285. With the same Qwen topic decisions and permuted Fari topic histories, the middle 95% of 10,000 simulated runs selected 48 to 152 specialists. The real histories gave 281.

### How many resolved events helped?

| Observations per topic and contributor | First specialist | First forecast | Confirmation specialist | Confirmation forecast |
|---|---:|---:|---:|---:|
| 4 | 190 | 234 | 127 | 225 |
| 16 | 248 | 251 | 273 | 251 |
| 64 | 271 | 255 | 281 | 252 |

These rows hold Qwen’s topic answers fixed and vary only the Fari snapshot. Sixteen observations came close to the 64-event forecast score in both studies. Four were much less stable. Sparse histories can tie or overrate a lucky contributor. Real contributors may disagree less often or change skills over time. The experiment did not measure drift or correlated errors.

## Reproduce the live collection

The replay checks the recorded logs and never calls a model. For optional live collection, use the [pinned local Qwen3 8B Q8_0 setup](../docs/handoff.md#reproduce-and-inspect) and [unrestricted decoder](../retrieve/decode.cpp) on a separate inference host. The recorded GPU was a 3090. Each launch clears attention state between batches and uses separate sequences with a 20-token limit. Only one uppercase letter after trimming is valid. All other replies score zero.

1. Run `node domains/panel.cjs`, `node domains/learn.cjs` and `node domains/prompts.cjs`. The three processes simulate events, publish counts and generate blinded input. For confirmation add `--confirm` to each Node command and use `build/domains-new` and `domains/results/new`.
2. Send only `build/domains/local.in`. Run `./decode Qwen3-8B-Q8_0.gguf < local.in > qwen.jsonl`. Put the answers in `domains/results/` in a scratch checkout. Run `node domains/route.cjs` and `node domains/focus.cjs` to seal choices and extract the selected rows.
3. Send only the resulting `focus.in`. Start the same decoder again and redirect the output to `focus.jsonl`. Return that log to the corresponding results folder. Score locally with `python3 domains/score.py` and `python3 domains/focus-score.py` (also add `--confirm` for the second study). The checks pin the published prompt streams. A changed topic decision requires a separately versioned follow-up stream. Keep the published logs intact.

The four recorded launches produced 5,184 isolated responses. There are only 576 held-out forecast events. All methods reuse those events within a panel.
