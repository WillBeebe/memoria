# Can Memoria decide when to explore again?

**Yes, when mistakes give it evidence.** A reader using an error alarm reached **83.21%** accuracy across three changing environments. The [previous winner](../budget/long-run.md), which stopped forcing visits after 96 rounds, reached **76.18%**. The alarm made 4,314,515 more correct forecasts in 61,440,000 decisions per policy. The paired gain was 7.02 percentage points (95% interval +6.84 to +7.21).

This is a simulated test of a fixed [Fari controller](controller.fari). We chose the rule and thresholds before scoring. When and where to explore are determined online from selected grades. The algorithm was given no change calendar and no hidden feedback. It did not learn the thresholds or train a language model.

## The rule

After 64 unscored warm-up rounds, the reader begins with the same 96 rounds of risk-directed exploration as the prior experiment. Then each topic tracks ordinary forecast errors. A miss adds three points. A hit subtracts two, down to zero. Reaching 18 queues 12 visits to the topic's least recently consulted alternative, beginning no earlier than the next round. The controller clears the score and waits 64 rounds after the last visit before listening for another decline on that topic.

At most one topic can probe per round. Older bursts go first, ties by topic index. All eight choices are sealed together. Each topic gets exactly one selected grade. Forced visits update the source's last eight grades and never count as leader mistakes. Every policy can switch leaders after errors even with no forced visits.

## Test and controls

We [committed the protocol](protocol.md) before scoring. Each of 256 new networks faced four futures with identical draws, source assignments and event schedules. Sixteen hidden dates cover 10,000 scored rounds. At each date two randomly chosen topics switch state, potentially reversing an earlier change. The ordinary leader and outsider start at 78% and 38%. They move to 40% and 94% abruptly or gradually over 16 rounds. In the silent world only the outsider changes. Stable holds all skills constant. The other two sources stay at 55% and 58%.

The changing-world table pools abrupt, gradual and silent equally. Probe use is the fraction of scored rounds with one forced visit. Adoption counts five choices of the new best source in an eight-round window within 128 rounds of a later change.

| Policy | Accuracy | Probe use | Adoption |
| --- | ---: | ---: | ---: |
| Alarm | 83.21% | 11.90% | 79.77% |
| Alarm plus an idle check every 64 rounds | 83.14% | 14.14% | 80.67% |
| Same alarm probes shifted in time | 80.75% | 11.90% | 57.23% |
| One check every 64 rounds after 96 | 79.80% | 2.51% | 39.92% |
| Risk-directed probe every round | 79.65% | 100% | 96.95% |
| Stop after 96 | 76.18% | 0.96% | 35.26% |
| No forced visits | 75.73% | 0% | 34.02% |

The shifted control circularly moves the completed alarm calendar after round 96 by a random nonzero offset. It preserves each topic's probe count and uses its own source histories. Both readers spent exactly 913,558 probes. The alarm gained **2.46 points** (+2.36 to +2.56), or 1,512,015 additional hits. This comparison isolates timing against that particular rescheduling. It requires a completed run, so it is a retrospective diagnostic.

## Did curiosity actually return?

We exclude the first event, which lands in the initial exploration period. Across the next 15 events in each of 768 changing runs, both affected topics together give 23,040 topic changes. We count newly queued bursts even if they wait for a previous burst to finish. A burst already running does not count. Lag starts at zero and only includes starts in the first 64 rounds. The horizon and windows were fixed before scoring.

| Future | New start in prior 64 | New start in first 64 | Other topics in first 64 | Median lag if triggered |
| --- | ---: | ---: | ---: | ---: |
| Abrupt | 5.65% | 75.39% | 5.31% | 16 |
| Gradual | 5.78% | 74.57% | 5.75% | 25 |
| Silent, both directions | 6.21% | 26.97% | 5.76% | 17 |
| All changing | 5.88% | 58.98% | 5.61% | 21 |
| Stable, matched dates | 10.00% | 10.00% | 9.90% | 30 |

Every changing run had an affected-topic restart near at least two distinct later events. Across 11,520 later events the alarm fired for at least one of the two affected topics 8,983 times. The fraction of affected-topic visits spent probing went from 1.08% before onset to 10.89% in the first 64 rounds, then 1.40% in rounds 192–255. The overall rise in alarm starts was 53.09 points (+52.29 to +53.91). These are reactions to observed errors. Window counts include coincidental starts.

**Quiet improvements are a blind spot.** When a weak source improved while the incumbent stayed good, 337 of 4,101 cases (8.22%) triggered a burst within 64 rounds, down from 10.51% beforehand. Only 718 adopted it within 128 rounds. A periodic check added to the alarm lifted this to 825. When the outsider lost its skill again, 48.45% triggered. Adding periodic checks helped silent-world accuracy by 0.26 points but cost 0.07 points overall.

**Stable networks still generated 125 bursts per run on average.** Random mistakes and poor current choices can both fire the alarm. The controller used 15.97% of rounds there, more than in the changing worlds. Stable accuracy nevertheless rose by 0.47 points over stopping (+0.33 to +0.63). The detector measures trouble with the current choice. A burst alone cannot establish that skill changed.

The [intrinsic curiosity study](../intrinsic/README.md) tests whether learned revisits can address this blind spot.

## Run locally

Use Node 22+ and Python 3.10+. No inference service, external data or dependencies are needed. Run from the repository root.

* `make renew` runs the tests, generates all histories, audits them, scores paired outcomes and compares the [published results](results/score.json). Allow about 0.6 GB of temporary disk space under `build/renewal`. The [generator](run.cjs) uses up to four local workers.
* `make renew-audit` reuses those traces. The [independent implementation](audit.cjs) reconstructs all 573,440,000 scored choices and grades plus warm-up, checks common prefixes, the evidence queues, timing shifts and per-topic budgets. `make renew-score` repeats the [paired analysis](score.py). Each interval resamples 256 whole networks 10,000 times, retaining the matched policies and futures. Secondary contrasts have no multiple-testing correction.
* `make test` runs one full network plus trigger, cooldown, persistence, corruption and report checks. `make verify` also compiles Fari and builds `build/Renewal.html` from the saved results. Each plot bin covers 32 rounds starting at −64. Stable dates have no new best source. The stable adoption field in the raw output refers to the corresponding hypothetical target and is excluded from the report.

The reader can be used separately with permanent topic and contributor indices.

```js
const {reader, learn} = require('./budget/bank.cjs')
const config = {method: 'alarm', count: 1, bank: learn(require('./budget/results/model.json'))}
const agent = reader(config)
const batch = agent.open()
// Use one verified grade for each chosen slot in batch.sources.
agent.resolve(batch, [1, 0, 1, 1, 1, 1, 0, 1])
const resumed = reader({...config, snapshot: agent.freeze()})
```

Each snapshot preserves pending visits, queued start times, accumulated mistakes, cooldowns, historical grades and bank identity. Keep the index mapping with the snapshot. These measurements assume immediate feedback, long gaps between shifts and the stated skill distributions. Real agents, delayed outcomes, different costs and shorter gaps may behave differently.
