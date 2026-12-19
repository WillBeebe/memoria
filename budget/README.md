# Where should Memoria spend a probe?

When the reader has to explore, **check the topic whose leader is most likely to be wrong now**. In a fresh simulation this beat both rotation and chasing the fastest increase in risk. If discovery has no value beyond the next 96 rounds of accuracy, the reader did best with no forced probes.

The [10,000-round continuation](long-run.md) also tests what happens when the reader stops forcing visits after round 96.

Run `make budget` offline with Node 22+ and Python 3.10+. Run `make verify` with the Fari compiler to generate `build/Budget.html`. The [original plan](protocol.md) and [follow-up plan](followup.md) were each committed before scoring their respective test networks.

## What the reader actually learns

Each topic has four anonymous sources. The reader gets one binary grade for the source it chose. After 64 round-robin visits per topic it consults the source with the most hits in its own last eight grades, unless it spends a probe on the least recently consulted alternative. Each probe **replaces** a forecast. All eight decisions are sealed before seeing the first grade.

In 2,048 simulated networks a random topic received a probe each round. From 1,458,176 complete eight-round windows, the [shared bank](results/model.json) keeps counts and sums for 72 combinations of leader hits, margin, alternative age and recent trend. It stores no individual examples. The leader's miss rate estimates risk. The difference in eight-round hits between probing and staying estimates value under future random probes. This estimate may change when a different policy controls later rounds. The bank shrinks estimates toward the historical action mean with 64 pseudo-observations.

The [Fari scheduler](budget.fari) uses [per-topic Fari histories](../curiosity/router.fari). It rounds priority to a millionth, breaking ties toward the longest waiting topic then the lowest index. The first round in four rotates through the oldest topics to limit neglect. A fresh process loads the shared estimates with no test history. Only local histories change during evaluation.

## First test · equal exploration budgets

Each of 256 previously unseen networks had four matched futures. Two topics either stayed stable, improved quietly, changed abruptly or changed gradually. Every policy below spent one probe per round except the last. The accuracy denominator is 786,432 forecasts per row. Adoption means selecting the improved source at least five times in a trailing eight within 56 rounds after onset. The stable column counts false adoptions of the weak source at the matching date. Each adoption column has 512 opportunities.

| Policy | Accuracy | Silent | Abrupt | Gradual | Stable false alarms |
| --- | ---: | ---: | ---: | ---: | ---: |
| Rotation | 69.96% | 205 | 405 | 381 | 43 |
| Random | 69.82% | 191 | 402 | 363 | 41 |
| Recent decline | 70.28% | 224 | 438 | 400 | 40 |
| Recorded Qwen votes | 70.51% | 208 | 426 | 393 | 32 |
| Current risk | 71.01% | 232 | 460 | 432 | 23 |
| Eight-round value without trend | 70.82% | 228 | 444 | 425 | 40 |
| Eight-round value | 70.80% | 219 | 448 | 424 | 41 |
| No probes | 71.91% | 99 | 280 | 266 | 50 |

The primary comparison, eight-round value versus rotation, gained **0.84 percentage points** (paired 95% interval +0.63 to +1.06). With two probes the gain was 1.17 points (+0.96 to +1.38), though both policies made fewer correct forecasts. Removing trend from value had little effect. On 688,128 observed leader grades in the randomized arm, mean squared probability error fell from 0.200280 for constant risk to 0.196985 without trend and 0.196796 with trend. Smaller is better.

The Qwen baseline averages the two presentation orders in the [previous recorded study](../curiosity/README.md). This experiment measures a Fari scheduler using simulated contributors. It makes no new language model calls and gives no evidence of a model changing its weights.

## Fresh follow-up · rising risk and optional spending

After seeing the first panel we froze a second test with 256 new networks. Rising risk measures the change in estimated error probability over four rounds on the same topic, even if its leader changed. Optional uses the oldest-topic reservation and spends extra probes only for positive estimated eight-round value. Every fourth uses only the reservation. A no-probe reader can still switch after its current leader makes mistakes.

| Policy | Rounds with a probe | Accuracy | Silent | Abrupt | Gradual | Stable false alarms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Rotation | 100% | 69.70% | 206 | 428 | 400 | 59 |
| Current risk | 100% | 71.03% | 243 | 464 | 435 | 51 |
| Rising risk | 100% | 70.21% | 218 | 426 | 374 | 49 |
| Risk without trend | 100% | 70.90% | 226 | 458 | 417 | 46 |
| Optional | 29.19% | 71.55% | 162 | 378 | 334 | 53 |
| Every fourth | 25% | 71.70% | 156 | 351 | 319 | 47 |
| No probes | 0% | 72.08% | 133 | 276 | 262 | 54 |

Current risk beat rotation by 1.33 points (+1.12 to +1.53) and rising risk by 0.82 (+0.62 to +1.03). Its 0.13-point advantage over risk without trend was uncertain (−0.02 to +0.29). Optional trailed every fourth by 0.15 points (−0.28 to −0.03) and no probes by 0.53 (−0.75 to −0.32). It beat mandatory risk probing by 0.52 (+0.29 to +0.75).

Current risk sent 25.9% of probes to the two marked topics in the 16 rounds before onset. In the next 16 rounds the share reached **37.0% after abrupt change**, 32.9% after gradual change, 24.3% after silent improvement and 26.8% in stable controls. Uniform allocation is 25%. Unannounced random changes have no advance signal here. A reader can react to observed trouble. It can discover a silent improvement only after consulting the improved source.

## Reproduce and inspect

1. `make budget-fit` builds the bank from chosen grades and compares it byte for byte. `make budget` adds new reader processes and both panels. All binary traces stay in `build/budget/`.
2. [Independent Python replay](audit.py) reconstructs the seeded environments, chosen grades, bank, priorities, source choices and budgets. It checks equality of stable and silent histories until first contact, including the entire batch of choices at contact.
3. [Original scores](results/score.json) and [follow-up scores](results/follow.json) contain separate conditions, paired differences in percentage points, and trace digests. Entries in `pairedPoints` are estimate, lower bound and upper bound. Each interval resamples 256 whole networks with replacement 10,000 times. Matched futures and policies stay together. Secondary comparisons have no multiple-testing correction. The reported medians include adopters only.

To reuse the scheduler, assign permanent indices to eight topics and four sources per topic. Keep that mapping with the snapshot.

```js
const {reader, learn} = require('./budget/bank.cjs')
const bank = learn(require('./budget/results/model.json'))
const config = {method: 'risk', count: 1, bank}
const agent = reader(config)
const batch = agent.open()
// Obtain exactly one verified grade for each entry in batch.sources.
agent.resolve(batch, [1, 0, 1, 1, 1, 0, 1, 1])
const resumed = reader({...config, snapshot: agent.freeze()})
```

The first 64 batches warm up the local history. A snapshot includes the policy, bank identity, topic histories, prior probe times and, for rising risk, the last four cell vectors. It can only be taken between resolved batches. A digest checks integrity. Protect stored snapshots and the topic mapping separately. Results assume immediate feedback, a finite horizon and the simulated skill distribution. Real application accuracy, delayed feedback and longer-term discovery value remain open.
