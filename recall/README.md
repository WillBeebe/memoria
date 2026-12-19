# Remembering former partners

## How the reader works

The [original link reader](../links/README.md) starts without a map and learns slowly from the grades of the contributors it selected. The [Fari memory](memory.fari) remembers a pair after its slow link has been active for 128 consecutive decisions. This makes that pair eligible for fast recall. An archived relationship carries no voting weight on its own. The archive records past eligibility and does not expire during these runs.

When a remembered pair is apart, two models compete on each new observation. One predicts the selected grades assuming a common hidden bit. The other predicts them assuming two independent bits. Each updates its forecast with the observed grades, then applies the 1/24 flip probability. The ratio of the predicted probabilities multiplies a running evidence score. Known 70% and 40% hit rates and aligned role meanings are assumptions of the experiment. A miss has probability 30% or 60%, respectively.

The score starts at one, cannot fall below one, and caps at four times the opening threshold. The usual threshold is 128. The cautious variant uses 2,048. A temporary link closes below four. While the ordinary link is active the score resets to one. The filters continue updating from local observations. This score is a decision rule, not a probability of being right. Only direct peers lend votes. Recall can affect future selected grades but can never directly mark itself as an ordinary link.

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

The returned ticket contains `choices`, the actual `links` mask and the underlying `slow` mask. For `peers:32` or `peers:128`, pass a third argument to `resolve`, a `Uint32Array` of 8 or 32 words respectively. Pack 32 peer signs per word in domain-major order. Bit positions must refer to the same independent tasks across domains. Never pad missing reports or repeat signs. Snapshots are for trusted local use between resolved rounds. Keep domain order and role meanings unchanged. The format includes both filters, archive streaks, active overrides, evidence scores and the [ordinary link snapshot](../links/reader.cjs). A new process can resume a history. Independently learned histories cannot be summed together.

## Replay

Run the commands below from the repository root. The simulation and [independent numerical check](audit.cjs) use the same generated potential outcomes. The latter reconstructs the sharing graph, peer factors, selected grades and decisions without calling the learner. The scorer checks denominators and common cohorts. The summary includes a digest over the choices, graded outcomes and active graphs of all 8,192 histories.

```sh
node recall/test.cjs
make recall-development
make recall
# With FARIC pointing to the Fari compiler
node recall/view.cjs
```

Open `build/Recall.html` locally. Seed-level measurements stay in `build/recall/audit.json` after a full replay. See the [protocol](protocol.md), [settings](frozen.md), [development sweep](results/dev.json) and [scores](results/score.json).
