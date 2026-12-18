# How much should each reader trust a contributor?

With one simulated shipment report on 128 new reworded routes, Memoria recovered **107 routes for Qwen3 8B and 128 for DeepSeek Flash**. The earlier fixed rule got 99 and 111. Qwen benefited from weaker evidence. DeepSeek already had every route right and learned to disregard the reports entirely.

[Protocol committed before scoring](protocol.md) · [Frozen counts](results/ledger.json) · [All results](results/score.json) · [Model and parser details](../docs/flash.md)

## Replay offline

Run from the repository root with Node 22+ and Python 3.10+. No model, API key or downloads are required.

```sh
make trust
node trust/query.cjs --reader qwen --root 1 --mode three
node trust/query.cjs --reader deepseek --root 1 --mode one
node trust/query.cjs --reader qwen --root 1 --mode shared --original --downstream
```

Choose a root from 1 to 64 and a mode from `alone`, `fixed`, `one`, `three`, `half` or `shared`. The CLI reads the frozen ledger and recorded reader decisions. It prints the path without opening the answer key. Use [the pinned compiler](../README.md) and `make verify` to build the interactive report in `build/Trust.html`.

## Learning from resolved outcomes

[The Fari ledger](trust.fari) holds up to 128 pairs of counters per domain. A publisher supplies stable contributor IDs, a scope and the expected count before each update. Only independently resolved outcomes should change the ledger. A reply from a peer is a prediction. It cannot resolve its own correctness.

* **Source accuracy.** The lane scope counts hits and misses for each reporter. For eight lanes, the estimated probability is `p = (hits + 1) / (reports + 8)`. On 384 historical reports each, north got 339 right, west 289 and east 42. The smoothed estimates were 86.7%, 74.0% and 11.0%. At or below chance (12.5%) the contribution is zero.
* **Reader reliance.** On a separate calibration set, count exact paths for four strengths in each reader and group. The strength multiplies the log odds of a correct report against a particular wrong lane, `log(7p / (1-p))`. Missing lanes incur no penalty. Ties favor less evidence. Unseen readers and incomplete calibrations default to zero strength. The [search](../beam/search.cjs) still opens up to twelve candidates together and can revisit earlier choices after delayed evidence arrives.
* **Peer advice.** In a separate experiment, count decisive term disagreements once per clue. A peer needs at least three wins and at least twice as many wins as losses. It may promote its top term within the reader’s own list. It cannot insert a missing term, supply a route or change a state prediction.

| Calibration, both wordings | Ignore | Quarter | Half | Full |
|---|---:|---:|---:|---:|
| Qwen, one source | 89 | 146 | **181** | 172 |
| Qwen, three sources | 89 | 185 | **196** | 188 |
| DeepSeek, one source | **256** | 255 | 240 | 219 |
| DeepSeek, three sources | **256** | 255 | 244 | 243 |

Publish the JSON from `freeze()` and reload it in a different process. To continue learning, restore a writable copy and publish a new snapshot. Each scope and source has its own update cursor. Duplicate source IDs in a search are rejected. The digest checks the content of a snapshot. The publisher is responsible for source identity, tracking unique events, coordinating writers and grouping correlated reports.

```js
const {restore} = require('./trust/bank.cjs')
const snapshot = require('./trust/results/ledger.json')
const serving = restore(snapshot)
const reports = serving.reports('qwen', 'one', [
  {id: 'north', hints: [0, 4, -1]} // lanes 0–7, missing -1
])
// Pass reports in the options to search() from beam/search.cjs.
const next = restore(snapshot, {resume:true})
next.record('lanes', 'north', 384, 1, 0) // one newly verified hit
const updated = next.freeze()
```

## Held-out results

We reused the [saved model outputs](../flash/results/) under the extended rules, including longer Qwen replies to clipped state prompts and leading direction letters. The hosted route was Ada’s Tencent DeepSeek Flash alias. Its exact model snapshot was unverified. This experiment changes how Memoria combines evidence, with no new inference or language model training.

We drew 192 pairs of routes from the same 4,096-card library. Sixty-four pairs measured reporters, 64 selected strengths and 64 tested the frozen choices. All five intended addresses per pair are disjoint across pairs and from past panels. Both wordings share the same underlying routes and reports. The new routes reuse a vocabulary of 48 concepts and 96 clues. The result measures transfer to new combinations, with limited evidence about new language.

| Exact routes out of 128 | Qwen reworded | DeepSeek reworded | Qwen original | DeepSeek original |
|---|---:|---:|---:|---:|
| Unaided | 63 | 128 | 37 | 128 |
| One fixed report | 99 | 111 | 75 | 114 |
| **One learned report** | **107** | **128** | **76** | **128** |
| Three equally weighted reports | 100 | 118 | 78 | 117 |
| Three learned reports | 110 | 128 | 84 | 128 |
| Reverse strongest and weakest weights | 73 | 128 | 49 | 128 |
| Always promote peer | 128 | 74 | 101 | 77 |
| Trusted peer on half the vocabulary | 79 | 128 | 68 | 128 |
| Trusted peer on all clues | 128 | 128 | 101 | 128 |
| Use the other reader alone | 128 | 63 | 128 | 37 |

The primary comparison keeps the single report and the same queries. On reworded clues Qwen gained 10 routes and lost two against the fixed rule. DeepSeek recovered 17 and lost none. Both directions were correct for 45/64 and 64/64 roots respectively. Requiring every address and generated state gave 321/384 and 384/384. The three starts reuse a search. Counting them as independent would inflate the sample size.

The gain varied. On the original wording Qwen gained four and lost three. Replaying the earlier reworded panel gave 101/128 for Qwen with either weight and 109 to 128 for DeepSeek. The corresponding original scores went from 78 to 83 and 109 to 128.

### Follow-up diagnostics

After scoring, we held one component of the policy fixed at a time. With one source, updating only source accuracy yielded 99 for Qwen and 113 for DeepSeek. Updating only reader strength yielded 106 and 128. Most of the one-source improvement came from calibrating the reader. With three sources, updating only source accuracy gave 111 and 122. Updating only strength gave 102 and 128. Full-strength learned sources got one more Qwen route than the chosen policy and cost DeepSeek six. We kept the original calibration and checked that every previously scored path stayed unchanged.

### Where the perfect peer result comes from

DeepSeek won all six decisive disagreements on the 24 calibration concepts. On 24 different concepts with two clues each, Qwen improved from 44/48 to 47/48 first choices with three promotions. DeepSeek stayed at 48/48. The half-coverage condition supplies peer rankings only for those 24 held-out concepts.

With full coverage, Qwen could use DeepSeek's cached first choices for every clue, including familiar ones. DeepSeek already solved every route alone. Repeated use of a few corrected terms can change many searches. The perfect reworded result depends on peer access, and the original phrasing still missed 27 routes. Unconditional promotion matched Qwen's assisted result and cost DeepSeek 54 reworded routes. Here the learned permission protected the stronger reader.

## Audit trail

[Panel generation](panel.cjs) separates queries from labels. [Training](train.cjs) freezes the ledger before [evaluation](evaluate.cjs) starts a fresh process. [Independent scoring](score.py) checks the splits, counts, calibration hits, allowed shortlist choices, old baselines, exact paths and intermediate states. The test labels are used only after evaluation saves predictions. The earlier panel is a replication. Three reporters are independently simulated, so these results do not establish how the rule handles correlated sources, changing expertise or open-ended conversations.
