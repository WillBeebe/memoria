# When does historical expertise stop helping?

**A reader that adjusted its curiosity as the pattern changed made 47,305 more correct predictions than the strongest fixed blend tested.** It was quicker to reduce its reliance on history than to restore it. The advantage is an average in simulation. With a consistently predictable recipient the fixed equal blend was slightly more accurate.

The reader is opt-in. The [previous experiment](../targeting/README.md) found that targeting former experts helped when the same people improved again, but cost accuracy when anyone could improve. We now change that rule twice without telling the reader. This is a Fari policy with small learned tables and local memory. No language model or remote inference is involved.

## What the reader learns

We simulated each of 256 training networks twice. In one version, a specific contributor for each topic could improve repeatedly. In the other, every improvement went to a newly drawn contributor. On training histories, we made two copies of a topic just before a possible revisit. One tried the alternative and the other stayed with its leader. Each received only the outcomes of its own choices for 384 ticks. Across 1,631,586 pairs, we learned two estimates of the gain from a trial, one per pattern.

The learner also counted what exceptional runs looked like in the two environments. Did the contributor start weak? Had that contributor reached this level before? Had someone else in the same topic done so? A run of at least 59 successes in 64 consultations supplies evidence. A sustained run counts once until a block of 52 successes or fewer. Evidence can point either way and fades with time. The resulting weight starts at 50% and controls how much each return estimate matters when choosing whom to revisit.

The shared [training counts](results/model.json) stay frozen. The [Fari policy](adapt.fari) updates private history using only observed grades. It shares evidence across topics within a reader. The [settings](frozen.md) describe the signal, decay, threshold and training assumptions. The weight measures reliance on the recurring rule. It is not a calibrated probability.

## Blind switches

Each held-out network has eight topics with four contributors in stable local slots. Their baseline success rates are 78%, 55%, 58% and 38%, privately permuted per topic. Sixteen hidden events each toggle two topics. A rising topic promotes one contributor to 94% until reversal. Recurring periods always promote the original 38% source. Random periods independently sample one of all four slots on every rise.

Period boundaries change only **future** assignments. Existing promotions persist. A reader can wait hundreds of rounds for the first evidence. There are 64 warm-up rounds followed by 10,000 scored rounds. Each reader makes all eight choices before seeing any outcomes. Each topic returns one selected grade. At most one exploratory visit replaces an ordinary forecast per round. All strategies retain the same error alarm.

On each of 256 previously unused networks we tested both switching orders and two constant controls, pairing the calendars, slots and random draws. Each run started fresh and retained its history across both changes. See the [plan committed before fitting](protocol.md) and [complete scores](results/score.json).

## Did it notice?

| New pattern | Recurring weight before → after | Shift toward new rule, points (95% interval) | Crossed in 2,000 ticks when initially favoring old rule | Mean delay in that group |
| --- | ---: | ---: | ---: | ---: |
| Random recipient | 56.8% → 32.0% | +24.78 [22.04, 27.41] | 288 / 319 (90.3%) | 847 |
| Recurring recipient | 32.8% → 54.3% | +21.49 [18.99, 23.89] | 310 / 408 (76.0%) | 1,125 |

Weights compare the last 512 rounds of the old period with the last 512 of the next. Both directions moved as planned. Subtracting the same signed changes in matching constant worlds gave +28.54 points toward random and +24.57 toward recurring. At the second switch the constant reader already has a different history, so this comparison is descriptive.

A crossing requires a complete post-switch window of 128 rounds averaging more than half the weight on the new rule. Misses cost 2,000 ticks. Across all 512 switches in each direction, including readers that already favored the new pattern, 479 crossed toward random and 407 toward recurring. Mean delays were 610 and 966 ticks. A crossing can be temporary. It does not locate the hidden boundary.

## Accuracy and the price of curiosity

Both switch orders together contributed 40,960,000 decisions and 6,606 neglected improvements. The alarm-only reader defines neglect by skipping a contributor during the 32 rounds before a rise at events 2–16. Adoption requires five visits in a complete eight-round window within 128 rounds after improvement.

| Reader | Correct | Adopted | Rounds probing | Adaptive accuracy minus this reader, points (95% interval) |
| --- | ---: | ---: | ---: | ---: |
| Alarm alone | 81.957% | 15.41% | 11.16% | — |
| Lifetime | 82.536% | 25.46% | 13.68% | +0.158 [+0.116, +0.201] |
| Previous targeting | 82.500% | 36.98% | 16.81% | +0.194 [+0.157, +0.233] |
| Fixed recurring | 82.392% | 59.20% | 22.35% | +0.302 [+0.269, +0.337] |
| Fixed random | 82.285% | 31.74% | 19.37% | +0.410 [+0.371, +0.450] |
| Fixed equal blend | 82.579% | 49.94% | 17.75% | +0.115 [+0.083, +0.149] |
| Adaptive | 82.695% | 48.53% | 18.50% | — |

The three fixed readers use the same two new tables and trial settings. Only the weight changes. The random rule uses a table trained on random recipients and still selects candidates by expected value. Equal weighting was the strongest fixed choice tested for overall accuracy. Against it, the adaptive reader gained on 168 networks and lost on 88, pairing each network's two orders. It adopted 3,206 contributors versus 3,299 for equal weighting and 2,443 for previous targeting. The fixed recurring reader found more improvements but used more probes and lost accuracy.

| Schedule | Adaptive accuracy | Difference vs equal blend in points (95% interval) |
| --- | ---: | ---: |
| Recurring → random → recurring | 82.759% | +0.055 [+0.013, +0.097] |
| Random → recurring → random | 82.630% | +0.176 [+0.125, +0.227] |
| Recurring portions of switching runs | 82.656% | +0.045 [+0.004, +0.085] |
| Random portions of switching runs | 82.733% | +0.186 [+0.142, +0.232] |
| Always recurring | 82.959% | −0.049 [−0.081, −0.015] |
| Always random | 82.685% | +0.193 [+0.150, +0.237] |

The primary checks required directional movement both ways and no pooled accuracy loss against either previous reader. Both passed. The extra comparison with each of the three fixed weights also passed on switching runs. Intervals use 10,000 paired bootstrap resamples of whole networks. They condition on the selected tables and settings. Secondary comparisons are unadjusted. These results do not guarantee a benefit for a different signal, independent changes across topics, every network or real contributors.

## Use the reader

From the repository root with Node 22+:

```js
const {reader, learn} = require('./budget/bank.cjs')
const {compile} = require('./adaptive/reader.cjs')
const config = {
  method: 'adaptive', count: 1,
  bank: learn(require('./budget/results/model.json')),
  interest: compile(require('./adaptive/results/model.json'))
}
const agent = reader(config)
const ticket = agent.open()
console.log(ticket.recurring, ticket.sources)
// Replace the example grades with verified outcomes for the selected slots.
agent.resolve(ticket, [1, 0, 1, 1, 0, 0, 1, 1])
const resumed = reader({...config, snapshot: agent.freeze()})
```

Use consistent topic and slot indices. A snapshot includes the mixture signal, slot histories, current trial and policy identities. The reader never receives the schedule. `fixedR`, `fixedU` and `fixedHalf` force weights of 1, 0 and 0.5 respectively.

## Reproduce

* `make test` checks signal and trial boundaries, restoration under active exploration, matched prefixes, altered choices, grades, probes and weights, and the first evaluation network. `make verify` recompiles Fari and generates the offline comparison at `build/Adaptive.html`.
* `make adaptive` regenerates training seeds 80000–80255 and the full evaluation on 100000–100255. It compares both the training bank and scores byte for byte. The [independent audit](audit.cjs) reconstructs every main-panel choice, grade, probe and applicable mixture weight from frozen counts and deterministic streams, covering 7,168 histories with 573,440,000 scored decisions plus warm-up. The workers keep one network at a time. No inference service is required.
* `make adaptive-development` reproduces the separate [12-setting sweep](results/dev.json) on 90000–90063. The sweep was used to choose the settings before opening the evaluation panel. Use Python 3.10+ for scoring.
