# Trust by domain

**Memoria can reduce its reliance on history in one domain while increasing it in another.** Across 512 simultaneous changes, it favored the correct rule in both changing domains in 261 cases (51.0%). With deliberately mismatched topic pairs this happened in 174 (34.0%). The domain reader made 14,000 more correct predictions than the previous global reader on 20,480,000 decisions. When all domains changed together, the global reader did better.

This is a simulation of four domains, each containing two topics. It uses [previously trained return tables](../adaptive/README.md) and a small [Fari module](domains.fari). Domain labels are known. The reader does not receive the changing rule, contributor roles, dates or grades from people it skipped. No language model inference was used.

## What changed

The [previous reader](../adaptive/reader.cjs) maintained a single weight for the rule that the same person tends to improve again. The new reader maintains a separate balance of evidence for each supplied domain. It uses that domain's weight to combine the two estimates of the value of trying a contributor. High weights favor the recurring rule. Low weights favor the rule trained on random recipients. A weight is a mixing coefficient, not a confidence estimate.

The reader still seals all eight choices before receiving feedback, with one selected grade per topic. At most one exploratory visit replaces a forecast per round across all domains. A contributor’s exceptional 64-visit block contributes only to its own domain. An earlier decline to five wins or fewer in eight selected grades allows a previously exceptional slot to signal again. The decline itself adds no evidence. A new signal still needs at least 59 wins in a complete 64-visit block.

We selected the [settings](frozen.md) on 64 development networks. Decay, weight scale and the decline rule also changed. To separate these effects we ran both a global reader with the new settings and a local reader with the old settings. We also paired each topic with one from a different domain, preserving group size and the new settings. Tests vary grades for one topic at a time while holding visits fixed. Unrelated balances stay unchanged. In a live run, taking the shared probe can still affect other domains' future visits.

## Two changes at the same time

The [plan](protocol.md) and [final settings](frozen.md) were committed before opening 256 new networks. Each has 64 warm-up rounds and 10,000 scored rounds. Within a topic four contributors start at 78%, 55%, 58% and 38% accuracy in random slot order. A rise promotes one contributor to 94% until a fall restores its own baseline. In a recurring period the original 38% source improves. In a random period a fresh uniform draw selects one of the four.

Two hidden boundaries split each run into three periods. Each period contains two opportunities for each domain to see an improvement, one per topic, with rises simultaneous across domains. The four trajectories are randomly assigned per network. A–D below align them for scoring only. Entries are mean weights on the recurring rule in the final 512 rounds of each period.

| Domain | Hidden pattern | First | Middle | Last | Local accuracy minus prior global, points |
| --- | --- | ---: | ---: | ---: | ---: |
| A | Repeat → random → repeat | 67.5% | 44.9% | 59.5% | +0.181 |
| B | Random → repeat → random | 50.4% | 54.8% | 40.1% | −0.108 |
| C | Always repeat | 67.9% | 70.7% | 69.3% | +0.342 |
| D | Always random | 50.1% | 42.2% | 40.0% | −0.142 |

The reader was initially near neutral for both random domains. Averaged across the two changes, the weight rose **9.53 points** [8.03, 11.02] where history became useful and fell **18.60 points** [16.84, 20.30] where the recipient became random. The two changing domains ended 14.64 points apart [13.03, 16.20]. The steady domains remained 28.94 points apart [27.29, 30.55] over the same windows. One common weight gives identical values in every domain by construction.

### Did both domains actually reverse?

* At the end of the new period, both changing domains favored their correct rules in **261 of 512** windows. That was 109 of 256 after the first switch and 152 of 256 after the second. The advantage over mismatched pairs was 16.99 percentage points [12.30, 21.48]. The paired advantage in final weight separation was 10.40 points [9.00, 11.79].
* Restricting to the 218 cases where both had favored their old rules, **91 (41.7%) reversed together**. This stricter question excludes cases in which one was already leaning toward the new rule.
* In 179 windows the newly recurring domain reached at least 55% and the newly random domain at most 45%. All four domains favored their correct rules simultaneously in **185 of 512** windows. The ordinary test uses strictly above or below 50%, with ties counted as misses.

## What it cost

| Reader | Correct | Improvements adopted | Rounds probing |
| --- | ---: | ---: | ---: |
| Prior global | 80.123% | 46.76% | 23.00% |
| Global, new settings | 80.130% | 48.94% | 22.10% |
| Mismatched pairs | 80.132% | 48.07% | 21.44% |
| Fixed equal blend | 80.155% | 53.97% | 22.23% |
| Local, old settings | 80.179% | 52.22% | 21.75% |
| Local, new settings | 80.191% | 48.77% | 21.14% |

Local accuracy gained 0.068 points [0.027, 0.109] against prior global and 0.062 [0.025, 0.098] against global with the same settings. It improved on 151 networks and declined on 105 versus prior global. Against the equal blend and old local settings, intervals included zero. The gain was not uniform across trajectories. The choice to adapt locally is optional.

The alarm-only reader skipped 4,136 improving contributors during the 32 rounds before a rise after the first event. This fixed cohort is the denominator for all adoption percentages in this panel. Adoption means at least five visits in any complete eight-round window within 128 rounds of improvement. Local adopted 2,017, versus 1,934 for prior global and 2,024 for global with the new settings.

## When to pool observations

| Panel | Both changing domains correct | Local accuracy | Change vs prior global, points | Change vs global with new settings, points |
| --- | ---: | ---: | ---: | ---: |
| Simultaneous opposite shifts | 261 / 512 | 80.191% | +0.068 [0.027, 0.109] | +0.062 [0.025, 0.098] |
| Sparse opportunities | 163 / 512 | 82.896% | −0.018 [−0.060, 0.023] | +0.048 [0.007, 0.088] |
| All change in sync | — | 80.054% | −0.215 [−0.268, −0.164] | −0.006 [−0.045, 0.033] |

Sparse schedules kept the prior 16 events, each toggling only two topics. Some periods had no new evidence for a domain. The comparison with prior global was inconclusive. When everyone switched together, prior global won. The comparison holding settings constant was inconclusive there, so we cannot attribute the whole loss to grouping.

All intervals are paired 95% percentile intervals from 10,000 resamples of entire networks. The primary separation and overall accuracy checks passed. Secondary comparisons have no multiplicity correction. These results describe a synthetic game with known topic groups. They do not demonstrate that a reader can discover domain boundaries or predict changes in real contributors.

## Use the reader

From the repository root with Node 22+:

```js
const {reader, learn} = require('./budget/bank.cjs')
const {compile} = require('./adaptive/reader.cjs')
const {byDomain} = require('./localtrust/reader.cjs')
const returns = compile(require('./adaptive/results/model.json'), {keep: 925})
const topics = [0, 0, 1, 1, 2, 2, 3, 3]
const config = {
  method: 'domainAdaptive', count: 1,
  bank: learn(require('./budget/results/model.json')),
  interest: byDomain(returns, topics, 200, 5)
}
const agent = reader(config)
const ticket = agent.open()
console.log(ticket.recurringByTopic, ticket.sources)
// Replace these example grades with verified outcomes for the selected slots.
agent.resolve(ticket, [1, 0, 1, 1, 0, 0, 1, 1])
const resumed = reader({...config, snapshot: agent.freeze()})
```

Use eight topic entries and consecutive domain indices beginning at zero. The last two arguments are weight scale in thousandths and the short decline threshold (zero disables it). The snapshot identity pins the map, settings and return bank. Keep topic order and slot identities stable.

## Reproduce

* `node localtrust/test.cjs` checks single-group equivalence, signal isolation, active trial restoration, trace tampering, and all 21 histories of the first evaluation network. `make verify` recompiles the Fari runtime and generates `build/DomainTrust.html`.
* `make localtrust` simulates seeds 120000–120255 under all three panels. Independent [schedule](audit.cjs) and [decision](../adaptive/audit.cjs) checks reconstruct 5,376 histories, including 430,080,000 scored choices plus warm-up. The [scorer](score.go) compares [published results](results/score.json) byte for byte via Make. Full histories stay in memory for one network per worker.
* `make localtrust-development` reproduces the three exploratory sweeps on 110000–110063. Use Node 22+ and Python 3.10+. No model server or cloud credentials are required.
