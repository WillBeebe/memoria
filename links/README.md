# Discovering when domains should share

Memoria learned which pairs should exchange evidence in a synthetic prediction game. **1,937 of 2,048 pairs (94.6%)** that separated and later returned followed the entire sequence. The reader first linked them, then stopped sharing, then linked them again. Learning live produced **260,774 more correct predictions** than freezing the graph early over 20,480,000 matched choices.

This experiment extends [trust by domain](../localtrust/README.md), where we supplied a map. Here the map, change times, and number of groups are hidden. We changed the task to give each domain a comparable local signal every round. Results measure prediction with two aligned contributor roles and repeated feedback. They do not establish that a language model can discover relationships between arbitrary bodies of knowledge.

## How a link earns trust

Each of eight domains chooses one of two contributors. Their roles have the same meaning across domains. A hidden bit makes one 70% accurate and the other 40% accurate. Related domains share a bit, which flips with probability 1/24 per round. Outcomes are otherwise independent. Fari seals all eight choices before the reader receives a single binary grade for each selected contributor.

The [Fari learner](links.fari) retains four fifths of each local trace and adds signed evidence from its new grade. For role 1 a hit adds 45 and a miss subtracts 55. Role 0 reverses the sign. The expected update is +15 or −15 depending on which role is better, whichever one we consult. This relies on the known 55% midpoint.

For each of 28 pairs the learner asks whether each domain's **previous** local trace predicted the other's next evidence. It averages the two directions and moves the pair score 1/384 of the way toward the result. A score above 5 starts sharing. A score below 3 ends it. The gap keeps borderline evidence from toggling the link every round. Each decision sums the local trace and those of direct neighbors. Borrowed votes never enter the stored traces. A link cannot pass a third domain's vote along a chain.

## Did the map track the changes?

We [reserved](protocol.md) separate seeds for development and evaluation and [froze](frozen.md) the policy after 64 development networks. Each of 256 unseen networks ran for 10,000 rounds from a cold start. The evaluator permuted domain identities separately per network. It aligned the letters below **only for scoring**. At two randomly jittered boundaries around rounds 3,300 and 6,600, the hidden groups changed and drew fresh bits.

| Pair or hidden group | First | Regrouped | Reunited |
| --- | ---: | ---: | ---: |
| Hidden groups | ABCD / EFG / H | ABE / CF / DGH | ABCD / EFG / H |
| A and C | 98.7% | 1.0% | 98.5% |
| C and F | 0.9% | 97.0% | 2.0% |
| A and B | 97.5% | 97.9% | 98.1% |
| A and H | 1.6% | 1.3% | 0.9% |

Entries are the fraction of decisions with a link active in the last 512 rounds of each period. In those windows **97.58%** of active links connected true partners, and the reader found **98.22%** of true links. Across **all** rounds, including startup and transitions, precision was 91.56% and recall was 86.05%. It shared across unrelated pairs 3.36% of the time overall and 1.03% in the late windows.

Eight original pairs per network separated and returned. We required the right state throughout the final **64 consecutive decisions** of each period. Of 2,048 possible round trips, 2,011 pairs were initially linked, 1,979 also disconnected, and 1,937 also returned. The network-level 95% interval for the full cycle rate is 93.52–95.64%. A pair that never connected gets no credit for being disconnected later.

| Changed relationship | Possible | Correct for prior 64 | Median rounds | Mean rounds | Missed by 1,000 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Stop sharing | 3,584 | 3,512 | 328 | 363.9 | 28 |
| Start sharing | 3,584 | 3,528 | 464 | 494.0 | 107 |

Timing includes both boundaries and counts through the first 64 consecutive correct decisions after a change. Delays are conditional on the prior stable state and capped at 1,000 rounds, including failures. These are different samples from the full-cycle measure. Rejoining uses current evidence. There is no separate archive of earlier partnerships.

## Did learning improve predictions?

Each reader faced identical potential grades but saw only its own selected grades. The frozen reader learned the same links for 2,000 rounds and then kept them fixed. All readers continued updating local traces.

| World | Live links | No sharing | Pool all | Frozen links | Live minus best alternative, points [95% interval] |
| --- | ---: | ---: | ---: | ---: | ---: |
| Regroup and reunite | **63.98%** | 61.90% | 60.15% | 62.71% | +1.273 [1.246, 1.300] |
| Reset groups every 400 rounds | **62.80%** | 61.84% | 61.00% | 61.55% | +0.963 [0.941, 0.984] |
| All independent | 61.72% | **61.90%** | 57.19% | 61.69% | −0.176 [−0.184, −0.168] |
| All together | 65.86% | 61.89% | **66.02%** | 65.85% | −0.162 [−0.168, −0.156] |

On the main reunion test the live reader gained 2.081 points [2.064, 2.098] over no sharing and 3.833 [3.798, 3.867] over pooling. During the middle period alone it gained 4.296 points [4.233, 4.359] over frozen links. Intervals are descriptive normal intervals on paired differences across 256 networks. Each network gets equal weight, including when the middle period varies in length. The best alternative in each row is selected descriptively. All pairwise differences are in the [score file](results/score.json).

The rapid test redraws two groups of four every 400 rounds. Some partnerships survive by chance. Only 64.63% of active links were correct and 51.39% of genuine links were active. Even this partial map helped prediction. In the independent world false links were active 1.23% of the time. In the common world a reader that shares immediately avoids the cost of waiting for evidence.

## Use a fresh reader

From the repository root with Node 22 or newer, run the following example to resume from a serialized snapshot.

```js
const {reader, restore} = require('./links/reader.cjs')
const agent = reader()
const ticket = agent.decide()
agent.resolve(ticket, 0b10010101) // one verified result per chosen contributor
const saved = JSON.stringify(agent.snapshot())
const fresh = restore(JSON.parse(saved))
console.log(fresh.decide())
```

Bit zero in `choices` or the selected grade byte belongs to the first domain. A grade bit of one indicates a hit. The `links` bitset enumerates unordered pairs in lexicographic order, starting with AB, AC and ending with GH. Preserve domain ordering and role orientation across readers. Save only between completed rounds. Snapshots preserve scores **and** active bits because either state is possible between thresholds. They describe one history and are intended for trusted local storage. They cannot be added like independent outcome counts.

## Reproduce

Run from the root. The simulations use local CPU and the checked-in Fari runtime. No inference service is needed.

```sh
node links/test.cjs
make links-development
make links
# With FARIC pointing to the Fari compiler
node links/view.cjs
```

The first command checks sealed choices, alternate unselected grades, tamper detection, stable windows, snapshot restarts and the first evaluation seed across all four worlds. Full replay reconstructs every decision, selected grade and link mask in a [separate implementation](audit.cjs) using the same generated potential grades. It compares the aggregate scores and a digest over all paths. The [scorer](score.py) reads network records in `build/links/audit.json`. The interactive report opens locally at `build/Links.html`. Run `bash verify.sh` for the repository replay and reports.
