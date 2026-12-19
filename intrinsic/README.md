# Learning when to revisit a contributor

**The reader that remembered lifetime performance nearly doubled adoption of neglected contributors after a silent improvement.** It also made 251,764 additional correct forecasts in 61,440,000 decisions across changing environments. These are two separately planned simulations. Both use the [same repeated-change design](../renewal/README.md) with new network seeds, one verified grade per topic and no language model calls in the experiment.

## The two tests

We committed [the initial plan](protocol.md) before training. We defined a discarded source as one the reference alarm had skipped for all 32 rounds before a silent improvement. Every policy is compared on those same cases. Adoption means choosing the improved source at least five times in a complete eight-round window within 128 rounds. The two required outcomes were better adoption and better overall accuracy across changing worlds, each with a paired 95% lower bound at least zero.

| Training horizon | Alarm adoption | Learned adoption | Accuracy change vs alarm | Both goals met |
| --- | ---: | ---: | ---: | --- |
| 128 rounds | 558 / 3,783 | 606 / 3,783 | +0.013 points [−0.011, +0.037] | No |
| 512 rounds | 546 / 3,746 | 1,085 / 3,746 | +0.410 points [+0.383, +0.437] | Yes |

The first reader learned from recent grades, past peaks and time since the last consultation. Only three of 72 patterns qualified. The adoption gain was 1.27 points [+0.21, +2.36]. A small accuracy loss remained plausible. We then committed [a second plan](longer.md) and used a different set of 256 test networks. The follow-up changes both the available history and how far ahead the training comparison looks. We cannot separate their individual contributions from this experiment.

## What the second reader did

The reader tracks each contributor's lifetime successes and consultations within its topic. In the second panel it first contacted 1,320 of the 3,746 improved sources in 128 rounds, versus 700 for the alarm. Median delay among those contacted was 55 versus 60 rounds. Adoption increased by 14.39 points [+12.97, +15.86]. Over rounds 128–255 after improvement, these sources received 39.66% of visits versus 21.75%. Across **all** silent promotions, including those outside the discarded cohort, adoption rose from 672 to 1,230 out of 4,078.

| Strategy on the same follow-up networks | Adoption among discarded sources | Correct across changing worlds | Rounds with a probe |
| --- | ---: | ---: | ---: |
| Error alarm alone | 14.58% | 82.78% | 12.34% |
| Alarm plus periodic single visit | 19.62% | 82.74% | 14.56% |
| Alarm plus oldest-first trial | 22.88% | 82.78% | 15.96% |
| Original learned rule | 15.56% | 82.81% | 12.94% |
| Lifetime counts | 28.96% | 83.19% | 14.18% |

More contributors came back into use, but **71% still went unadopted** in the window. The learned reader spent more rounds exploring than the alarm. One probe replaces an ordinary forecast. No extra grades are available. Even the oldest-first trial spent more visits on exploration than the lifetime policy and found fewer improved sources.

| Environment | Alarm accuracy | Lifetime accuracy | Difference in percentage points, paired 95% interval |
| --- | ---: | ---: | ---: |
| Silent changes | 81.56% | 82.66% | +1.101 [+1.033, +1.170] |
| Abrupt changes | 83.41% | 83.47% | +0.058 [+0.032, +0.084] |
| Gradual changes | 83.36% | 83.43% | +0.071 [+0.048, +0.096] |
| Stable | 75.88% | 75.98% | +0.106 [+0.074, +0.137] |

All four mean differences were positive. That does not guarantee an improvement on every network or on real contributors. Stable networks keep the same skills throughout. The three changing worlds have 16 hidden events over 10,000 rounds. In silent changes, only a former outsider alternates between 38% and 94% accuracy. Adoption uses promotions at events 2–16. Accuracy includes reversals and all scored rounds. The intervals use 10,000 paired bootstrap draws of 256 whole networks with the ratio recomputed per draw. The second panel is a follow-up motivated by the first. Secondary comparisons have no multiplicity adjustment.

## How the policy learns

1. Generate alarm-only histories on 256 training networks. At regular eligible times, copy the observed history into two simulated readers for one topic. One tries a nonleader and the other stays with the leader. Compare total hits over the following 128 or 512 rounds including the trial. Both manage their own subsequent choices, ordinary errors and alarms. A copy observes only its selected grade. These training simulations assume the topic has no competition for probes.
2. Publish only counts and sums of paired gains and squared gains. The two fits used 833,306 and 800,439 pairs. Training windows can overlap, so the uncertainty penalty is a heuristic. The [Fari policy](interest.fari) discounts sparse estimates and passes only positive scores. It does not identify hidden events. Deployment receives no simulated future.
3. Give a new reader the frozen table. The first 96 scored rounds follow the previous risk policy. Every eight rounds after that, if no error alarm is pending, compare eligible alternatives last seen at least 32 rounds ago. The lifetime version combines smoothed historical rates for both sources with candidate experience, absence and the leader's recent wins. A trial ends on a miss, promotion, an alarm or eight visits. All eight forecasts are sealed before any grade enters memory.
4. Update the reader's local history on each observed outcome. The shared trial values remain fixed throughout evaluation. A snapshot includes the active trial, local counts, alarm state, grade histories and bank identities. Keep topic and source indices stable when restoring.

## Use the reader

```js
const {reader, learn} = require('./budget/bank.cjs')
const {compileBank} = require('./intrinsic/reader.cjs')
const config = {
  method: 'lifelong', count: 1,
  bank: learn(require('./budget/results/model.json')),
  interest: compileBank(require('./intrinsic/results/longer.json'))
}
const agent = reader(config)
const ticket = agent.open()
// Obtain one verified grade for each entry in ticket.sources.
agent.resolve(ticket, [1, 0, 1, 1, 0, 0, 1, 1])
const resumed = reader({...config, snapshot: agent.freeze()})
```

## Reproduce

Use Node 22+ and Python 3.10+ from the repository root. Allow about 1 GB for temporary results. No inference service is needed.

* `make intrinsic` regenerates both banks, simulates both test panels, checks every decision and grade, and compares the scores byte for byte. Training uses networks 10000–10255. The initial panel uses 20000–20255 and the follow-up 30000–30255. Raw histories stay under ignored build directories.
* After generating the histories, `make intrinsic-proof` runs the independent JavaScript audit and a separate native reference with a C++17 compiler. [Python](reference.py) prepares deterministic streams and priorities. [C++](reference.cpp) independently constructs the choices and grades without reading the recorded decisions. Python compares every byte across 10,240 histories, 819,200,000 scored choices plus warm-up. Both checks condition on the frozen training aggregates.
* Regular `make test` runs a complete network per panel and checks decision boundaries, interruptions, restoration, tamper rejection and published aggregates. `make verify` also compiles the Fari runtime and creates `build/Intrinsic.html`. The report reads the saved [initial scores](results/score.json) and [follow-up scores](results/long-score.json). Each comparison lists the estimate and lower and upper bounds in percentage points. The focal policy in the second report is `lifelong`.
