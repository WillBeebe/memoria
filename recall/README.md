# Remembering former partners

**With the original feedback, the reader did not reach 20 rounds.** The median start of a lasting reconnection fell from 401 to 224 decisions. With 128 additional independent simulated tasks per round, a cautious variant reached 14. Of 2,048 possible returns, 1,607 (78.5%) passed the full deadline test. Extra evidence accounted for the speed. The archive limited which pairs could borrow a vote early.

## Was a return real?

We reserved 256 fresh networks with eight anonymously permuted domains and 10,000 rounds each. The hidden groups move from ABCD / EFG / H to ABE / CF / DGH. Eight original links separate. AB never separates and is excluded. The same histories then branch into four endings.

* **Return** restores all eight separated pairs.
* **Stay** restores none. We redraw latent bits in exactly the same way as at a real regrouping.
* **Partial** restores the five separated pairs within ABCD. The three within EFG stay apart.
* **Echo** matches the real return through 19 observations, then breaks it. The first 20 decisions must be identical. We checked this for every policy and seed.

A strict return requires the pair to be linked throughout the last 64 decisions before separation, absent throughout the last 64 before the return, and active for decisions 20 through 83 after it. The decision at 20 uses only 19 new grades per domain. The persistence condition is evaluated later. All 2,048 eligible pairs count, including those never learned.

| Reader | Active at 20 | Strict at 20 | Median onset | Median confirmation | Timing misses | Prediction accuracy |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Original | 30 | 3 | 401 | 464 | 59 | 63.961% |
| Memory, solo | 71 | 10 | 224 | 287 | 51 | 63.990% |
| Memory + 32 peers | 788 | 663 | 26 | 89 | 120 | 64.092% |
| Memory + 128 peers | 1,926 | 1,570 | 10 | 73 | 189 | 64.115% |
| Cautious + 128 peers | 1,672 | 1,607 | 14 | 77 | 16 | 64.125% |

Timing uses the 2,007 previously absent pairs from the original policy. Onset dates the start of the first uninterrupted run of 64 active decisions. Confirmation counts through its end. We assign 1,000 to both if the run did not finish by 1,000 or if that reader lacked prior stable absence. The original study's 464 was a confirmation median across both changes. On the new seeds we also measured 464 for returning pairs alone. Prediction accuracy covers all 20,480,000 decisions per reader in the return world.

The cautious reader made 24,191 additional correct predictions over the original in the first 1,000 rounds after the return, a gain of 1.181 percentage points [1.131, 1.232]. Its median onset was four rounds slower than ordinary 128-peer recall, but it had 173 fewer timing misses. Its strict success interval was 76.67–80.26%. Intervals use paired network differences for comparisons and variation in rates across networks for single estimates. They are descriptive 95% normal intervals.

## What did it cost to trust a stale partner?

| Reader | Stay at 20 | Stay over 1,000 pair-rounds | Stay ever used | Partial stale at 20 | Partial true strict |
| --- | ---: | ---: | ---: | ---: | ---: |
| Original | 27 | 1.19% | 138 | 11 | 2 |
| Memory, solo | 62 | 2.87% | 353 | 27 | 7 |
| Memory + 32 | 67 | 2.89% | 1,064 | 22 | 411 |
| Memory + 128 | 48 | 2.12% | 1,516 | 14 | 960 |
| Cautious + 128 | 34 | 1.31% | 288 | 12 | 995 |

Stay counts use 2,048 stale pairs, the time average uses 2,048,000 pair decisions, and the partial columns use 768 stale and 1,280 returning pairs respectively. The 128-peer rules cleared the primary target of at least 50% strict returns and at most 5% stale use at 20 and averaged over 1,000 rounds in both controls. Yet the ordinary 128-peer rule used **74.0%** of stale pairs at least once in 1,000 rounds. Caution cut that to 14.1%. This distinction motivated the [follow-up](veto.md).

In the echo world the cautious reader still used 1,672 pairs at 20. The onset of sustained withdrawal took a median 14 decisions from the break. Of the 1,672, 35 were active on the 100th decision after the break. No reader using only these observations can know at decision 20 which twin will persist.

## Does the archive itself explain the speed?

Applying the same fast rule to **any pair** at 128 peers produced 1,567 strict returns versus 1,570 with memory. The difference was 0.146 percentage points [−0.271, 0.564]. The archive reduced sharing across unrelated pairs from 4.28% to 3.60% over the entire return world, a reduction of 0.679 points [0.632, 0.726]. Overall prediction accuracy fell by 0.177 points [0.168, 0.185] versus applying the rule everywhere. The archive restricts fast discovery of genuinely new partners too. These measurements do not support attributing the speed gain to memory alone.

## Can fresh evidence veto a stale recommendation?

The first experiment kept every ordinary link even when the new evidence opposed it. We [reserved 128 new networks](veto.md) to test a stronger rule. All three new variants use 128 extra tasks per round and an opening threshold of 16,384. The new safety target is at most 5% of stale pairs ever used in 1,000 rounds, separately for full and partial non-return. The deadline still requires at least half of the pairs to pass the strict test.

| Reader | Median onset | Strict by 20 / 1,024 | Stay ever / 1,024 | Partial stale ever / 384 | Return accuracy |
| --- | ---: | ---: | ---: | ---: | ---: |
| Original | 409 | 2 | 77 | 27 | 63.939% |
| Add only | 17 | 652 | 81 | 30 | 64.100% |
| Veto | 18 | 665 | 7 | 1 | 64.264% |
| Fresh only | 18 | 664 | 7 | 2 | 64.466% |

**Veto** continuously weighs fresh observations. It follows the ordinary graph until a pair has earned an archive entry. From then on, current evidence can either restore a link or block ordinary sharing. **Add only** retains the earlier strategy with a higher threshold. **Fresh only** applies the continuous score everywhere, including to complete strangers.

Each return accuracy covers 10,240,000 matched decisions. Across the 1,011 pairs in the common timing cohort, the middle half of onset times ranged from 286 to 549 rounds for the original, 13 to 23 for add only, and 13 to 23 for both veto and fresh only.

The veto reader passed the strict test on **64.94%** [62.00, 67.88] of possible returns. Median confirmation was 81 decisions. It used zero stale pairs at decision 20 in either non-return control. Over 1,000 decisions it used 7/1,024 (0.68%) in the stay world and 1/384 (0.26%) in the partial world. During a partial return it recovered 415 of 640 true partners by the deadline. In the deceptive echo it acted on the same 665 pairs at decision 20 as the genuine return. This counts immediate decisions only. It took a median 17 decisions after the break to begin sustained withdrawal. None of those 665 pairs was active on the 100th decision after the break.

**Fresh evidence explains the speed.** Fresh only also passed both limits. The veto reader's strict rate was just 0.098 points higher [−0.094, 0.289] and its prediction accuracy was 0.202 points lower [−0.211, −0.192]. The archive gives a policy the ability to distinguish former partners from strangers. This test provides no evidence that restricting rapid decisions to former partners is a better default. The simulations assume 1,024 independent-task signs per round in addition to the original eight grades. Zero risk and 20-round solo recall remain unproven. See the [follow-up scores](results/veto.json).

## How the reader works

The [original link reader](../links/README.md) starts without a map and learns slowly from the grades of the contributors it selected. The [Fari memory](memory.fari) remembers a pair after its slow link has been active for 128 consecutive decisions. This makes that pair eligible for fast recall. An archived relationship carries no voting weight on its own. The archive records past eligibility and does not expire during these runs.

When a remembered pair is apart, two models compete on each new observation. One predicts the selected grades assuming a common hidden bit. The other predicts them assuming two independent bits. Each updates its forecast with the observed grades, then applies the 1/24 flip probability. The ratio of the predicted probabilities multiplies a running evidence score. Known 70% and 40% hit rates and aligned role meanings are assumptions of the experiment. A miss has probability 30% or 60%, respectively.

The score starts at one, cannot fall below one, and caps at four times the opening threshold. The usual threshold is 128. The cautious variant uses 2,048. A temporary link closes below four. In the original add-only design the score resets to one while the ordinary link is active. The follow-up veto and fresh-only variants keep updating it continuously. The filters continue updating from local observations. This score is a decision rule, not a probability of being right. Only direct peers lend votes. Recall can affect future selected grades but can never directly mark itself as an ordinary link.

## What counts as an extra observation?

The solo reader gets one verified grade per domain each round. A synthetic peer handles a different one-shot task with the same partner groups, independent fair hidden bits per group, and independent errors per domain. Each peer reports eight signs, each 65% correct. This is the sign accuracy of a randomly selected role in the original 70/40 task. Two related signs agree with probability 0.65² + 0.35² = 0.545. Unrelated signs agree with probability 0.5. Each agreement multiplies evidence by 1.09, each disagreement by 0.91. The 32-peer experiment uses the first 32 of the same 128 tasks. Extra observations run from the beginning. No peer supplies a label, a change notification or the answer to the main task.

These are independent simulated tasks sharing one partition. The peer results cannot be extrapolated to duplicated memories, correlated agents, reversed roles or arbitrary semantic domains. No LLM or network inference was used for the simulation. Counts measure rounds of feedback, without a wall-clock claim.

## Save and resume

Run from the repository root with Node 22 or newer. This example uses one selected grade byte with bit 0 belonging to the first domain. A one means the selected contributor was correct.

```js
const {reader, restore} = require('./recall/reader.cjs')
const agent = reader({high:128})
const ticket = agent.decide()
agent.resolve(ticket, 0b10010101)
const fresh = restore(JSON.parse(JSON.stringify(agent.snapshot())))
console.log(fresh.decide())
```

To try the follow-up veto variant, initialize with `reader({peers:128, high:16384, gated:true, continuous:true})`. Setting `gated:false` with continuous updates selects the fresh-only comparison.

The returned ticket contains `choices`, the actual `links` mask and the underlying `slow` mask. For `peers:32` or `peers:128`, pass a third argument to `resolve`, a `Uint32Array` of 8 or 32 words respectively. Pack 32 peer signs per word in domain-major order. Bit positions must refer to the same independent tasks across domains. Never pad missing reports or repeat signs. Snapshots are for trusted local use between resolved rounds. Keep domain order and role meanings unchanged. The format includes both filters, archive streaks, active overrides, evidence scores and the [ordinary link snapshot](../links/reader.cjs). A new process can resume a history. Independently learned histories cannot be summed together.

## Replay

Run the commands below from the repository root. The simulation and [independent numerical check](audit.cjs) use the same generated potential outcomes. The latter reconstructs the sharing graph, peer factors, selected grades and decisions without calling the learner. The scorer checks denominators and common cohorts. The summary includes a digest over the choices, graded outcomes and active graphs of all 8,192 histories in the original run and 2,048 in the follow-up.

```sh
node recall/test.cjs
make recall-development
make recall
make recall-veto
# With FARIC pointing to the Fari compiler
node recall/view.cjs
```

Open `build/Recall.html` locally. Seed-level measurements stay in `build/recall/audit.json` after a full replay. See the [protocol](protocol.md), [settings](frozen.md), [development sweep](results/dev.json) and [scores](results/score.json).
