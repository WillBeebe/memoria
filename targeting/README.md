# Who improved while nobody was looking?

A fresh Memoria reader recovered **1,258 of the 2,635 silent improvements missed by the previous reader** on new networks. It also missed 136 that the previous reader caught. That leaves 1,513 misses, or 40.45% of the cohort. The gain depends on who can improve. When that person changed at random, the reader found fewer additional improvements and lost accuracy.

This is a selective-feedback simulation with a small learned table. No language model inference or weight updates were involved. The new reader is opt-in. The [previous study](../intrinsic/README.md) remains available.

## Same contributor can improve again

The [plan](protocol.md) and [frozen settings](frozen.md) preceded the test. We held out 256 networks, each with eight topics, four anonymous slots per topic, 64 warm-up rounds and 10,000 scored rounds. We repeated each network in four [matched worlds](../renewal/README.md). In the silent world the same source can toggle between 38% and 94% accuracy as a 78% incumbent keeps performing well. There are 16 hidden events per network. Each toggles two topics.

The alarm-only reference skipped the improving source in the preceding 32 rounds for 3,740 of 4,106 promotions at events 2–16. We use those same 3,740 opportunities for every policy. The previous study's 71% miss rate was on different networks. Here the lifetime reader missed 70.45%. A contact is one visit. Adoption requires five visits in a complete eight-round window. Times start at zero and charge 128 rounds for misses, including adoptions after the deadline.

| Policy | Contact by 128 | Adopted by 32 | By 64 | By 128 | Mean contact time | Mean adoption time |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Alarm only | 749 | 101 | 278 | 594 | 114.1 | 118.7 |
| Lifetime | 1,344 | 278 | 569 | 1,105 | 102.4 | 108.5 |
| Same gate, oldest first | 2,300 | 419 | 927 | 1,851 | 84.9 | 96.4 |
| Targeted | 2,579 | 651 | 1,250 | 2,227 | 74.7 | 86.6 |

Adoption increased from 29.55% to 59.55%, a gain of 30.00 percentage points (paired 95% interval +27.12 to +32.88). Contact came 27.77 rounds sooner (25.12 to 30.41) and adoption 21.93 rounds sooner (19.68 to 24.26). Counting all 4,106 promotions, adoption rose from 1,230 to 2,443.

| World | Lifetime accuracy | Targeted accuracy | Change in points (95% interval) |
| --- | ---: | ---: | ---: |
| Three changing worlds pooled | 83.462% | 83.512% | +0.050 [+0.036, +0.064] |
| Silent | 82.952% | 83.126% | +0.174 [+0.136, +0.212] |
| Abrupt | 83.738% | 83.725% | −0.014 [−0.023, −0.005] |
| Gradual | 83.697% | 83.685% | −0.011 [−0.021, −0.003] |
| Stable | 75.963% | 75.963% | 0.000 [0, 0] |

The pooled gain was 30,543 correct predictions in 61,440,000 decisions. Rounds with a probe rose from 13.97% to 15.09%. The oldest-first control used 19.00% and reached 83.203% accuracy. The gate and cadence are the same rules, but different choices lead to different histories and different numbers of probes. A probe replaces a forecast. There is no extra grade. The pooled accuracy criterion passed. The two small losses matter if an application sees mostly abrupt or gradual changes.

## Isolating who to revisit

The [Fari module](rank.fari) tracks the first 64 grades, recent performance, absence and exceptional past runs per slot. The offline trainer counts how often a candidate with that history was currently promoted in simulated training networks. It uses hidden training labels. Deployed readers get only the frozen [108 cells](results/model.json) and their own selected outcomes. A score is a smoothed priority. It does not certify that a change happened.

A hand-designed rule tuned on development networks activates targeting when the observed grades suggest that a contributor became unusually strong while another stayed strong. The prior lifetime policy runs otherwise. Every eight ticks with targeting active, the reader considers nonleaders last visited at least 32 ticks ago in topics outside cooldown. It starts a trial only when the highest score reaches 60,000. An error alarm takes priority. A trial stops at a miss, promotion to leader, interruption or eight visits. All choices are sealed before any grades arrive.

To separate ranking from extra exploration, we evaluated three picks on the **same 155,613 eligible lifetime histories** in the silent world. None of these diagnostic choices changed the history. The targeted pick was a currently promoted source 19.73% of the time, versus 1.04% for the oldest and 2.45% expected under uniform choice. The paired difference versus uniform was +17.29 points [+15.90, +18.74]. A currently promoted source was available on 66,045 occasions.

Some of those picks could be rediscoveries after earlier visits. Restricting credit to still-unvisited improvements within 128 rounds of a rise at events 2–16, the targeted pick succeeded on 6,188 occasions versus 1,127.05 expected under uniform choice. Only 19,348 pools contained such a source. These counts are opportunities, potentially several per event. The 5.49× ratio here describes hypothetical picks on frozen histories. It measures neither unique discoveries nor deployed adoption.

## When the recipient changes

After seeing the main results, we ran a [transfer test](transfer.cjs) without refitting. In 256 fresh networks each affected topic draws one of four slots uniformly on each rise. That slot becomes 94% accurate until the next reversal restores its own baseline. Before any evidence of a new rise, history alone cannot predict this uniform draw better than one in four within the affected topic. Later grades may help.

Of 2,782 discarded cases, adoption grew from 652 to 786 (23.44% to 28.25%). Contact came 4.20 rounds sooner on average. Accuracy **fell from 82.660% to 82.594%** (−0.065 points [−0.103, −0.030]). Historical identity is useful in the original generator. This stress test limits the claim that the policy will preserve accuracy in a different environment.

All intervals use 10,000 paired bootstrap draws of 256 whole networks, recomputing ratios per draw. The primary test required better adoption, earlier contact, better same-history ranking than uniform and no pooled accuracy loss. Secondary comparisons and the transfer check are exploratory. These fixed policies were trained and tuned once. Intervals reflect variation across test networks.

## Use the reader

From the repository root with Node 22+:

```js
const {reader,learn} = require('./budget/bank.cjs')
const {compileBank} = require('./intrinsic/reader.cjs')
const {compileRank} = require('./targeting/reader.cjs')
const lifetime = compileBank(require('./intrinsic/results/longer.json'))
const config = {
  method: 'targeted', count: 1,
  bank: learn(require('./budget/results/model.json')),
  interest: compileRank(lifetime, require('./targeting/results/model.json'))
}
const agent = reader(config)
const batch = agent.open()
// Obtain one verified outcome for each selected slot in batch.sources.
agent.resolve(batch, [1, 0, 1, 1, 0, 0, 1, 1])
const resumed = reader({...config, snapshot: agent.freeze()})
```

Keep topic and slot identities stable. The snapshot includes private history, partially completed blocks, topic votes and a digest tied to both banks and scheduler settings.

## Reproduce

* `make test` covers boundaries, interrupted histories, a restored reader, trace edits and first-network digests. `make verify` also recompiles Fari and generates the offline comparison in `build/Targeting.html`.
* `make targeting` regenerates the fit on 40000–40255, runs the original panel on 60000–60255 and transfer on 70000–70255, and compares the [scores](results/score.json) byte for byte. The [independent audit](audit.cjs) reconstructs main-panel routing and grades from seeds and frozen counts, covering 327,680,000 scored choices plus warm-up. Workers keep one network's traces at a time. The separate transfer run has seed and grade checks without a second full routing reconstruction.
* `make targeting-development` separately regenerates both development grids on 50000–50063. Their keys encode period, threshold and optional gate. The 0/0 row is the lifetime reference. The original simulator remains unchanged. These checks need Node 22+ and Python 3.10+, with no model server.
