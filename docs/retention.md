# What Memoria retains from its experiments

Use [bank](../bank) for observed symbol counts and the public [routing](../routing) package to choose whom to ask. The bank's existing CLI and snapshot format are unchanged. Routing is opt-in. These studies used synthetic populations, tasks and changes. The measurements below apply to their own panels.

## Evidence and implementation

Each study name links to its saved evidence. Entries marked “Fari study” still use their original replay harness. The Go library covers the decision rules named below. Historical model inference, training and scoring keep their original tools.

| Study | Evidence and limits | Reusable behavior |
| --- | --- | --- |
| [Pilot](../results/pilot/score.json) | The raw-count prompt reduced correct decisions from 93 to 77 out of 256. | [Bank](../shared.fari) keeps exact counts. Retain the failed prompt as a control. |
| [Confirmation](../results/confirm/score.json) | Percentages gave 153 correct vs 86 with the wrong room. Direct Fari lookup reached 191. | [Publishing](../bank/publish.go) isolates versions and rooms. Keep the wrong-room check in [replay](../cmd/replay). |
| [Scale](../results/scale/score.json) | At 4,096 writers per room Fari still scored 191. After a rule change, inherited percentages dropped the model from 85 to 62. | Use scoped summaries. Recheck recent outcomes before relying on a larger snapshot. |
| [Precision and transfer](../precision/results/summary.json) | On 42 covered cases the student scored 17 using teacher forecasts and 34 with observed frequencies at two decimals. | [Go](../bank/precision.go) and [Fari](../precision/policy.fari) preserve a unique leader. Keep votes out of observed counts. |
| [Numeric handoff](../handoff/results/validation/score.json) | Adjusted predictions scored 828/1,152 vs 824 direct teacher and 337 bare student. Retrieval explains most of this gain. | [TeacherVotes.Posterior](../routing/forecast.go) ports the [vote bank](../handoff/votes.fari) arithmetic. Preserve direct lookup and wrong-room baselines. |
| [Composition](../compose/results/holdout/score.json) | The student followed all steps on 627/648 new routes. An endpoint alone can hide wrong turns. | Fari study [route](../compose/route.fari). Keep individual transitions blind to adjacent edges. |
| [Retrieval](../docs/retrieval.md) | Wording changed path recovery from 34 to 61 of 128. Success was 179/183 given correct paths but 179/384 end to end. | Fari study [search](../retrieve/search.fari). Seal choices before consulting oracle maps. |
| [Beam](../beam/results/summary.json) | Width twelve reached 65 vs 62 greedy. With receipts, both twelve and three with backtracking reached 108. | Fari study [frontier](../beam/frontier.fari). Go `LanePenalty` applies report weights. Retain missing and shifted receipts and rank-13 recovery. |
| [Local context](../reach/summary.csv) | At 64 reads on one million records, a scaled index and pooled budget supported 16–17 linked facts at 95% on five synthetic rings. Fixed per-hop quotas supported seven. | [Read policy](../reach/policy.fari) reserves one read per later hop. [Scope and controls](../reach/README.md). |
| [Conditional search](../beam/conditional/results.csv) | With simulated receipts, one bounded path followed by three if unresolved matched twelve-wide accuracy on both wordings. Shifted evidence made this costlier than three alone. | [Qwen replay](../beam/conditional/README.md) charges both searches and separates sequential rounds from reads. |
| [Paired readers](../flash/results/score.json) | Assisted retrieval lowered one reader from 128 to 109 out of 128. | [Keep ordinal and likelihood scores separate](flash.md). Always include an unassisted control. |
| [Trust](../trust/results/score.json) | On new reworded routes Qwen gained 99→107 and DeepSeek 111→128. The latter selected zero report strength. Scoring changed since the paired study. | [Ledger](../routing/ledger.go) ports [trust](../trust/trust.fari) calibration. `Promote` may only pick from a reader's shortlist. `Reliance` breaks ties toward less help. |
| [Domains](../domains/results/new/focus-score.json) | A full table selected specialists 100/288 times vs 279 for a focused row. Topic then Fari selected 281 with 252 correct forecasts. | `Ledger.Choose` prefers local history per source, pools within a reader on a cold topic and abstains with no evidence. Score selection and forecast separately. |
| [Shift](../shift/results/score.json) | In the supplemental last-eight comparison a two-win lead cut stable false redirects from 16 to 6 of 36 streams with extra delay. | `Ledger` keeps exact counts plus the last 32 outcomes. [Recent](../shift/recent.fari) and [switch guard](../routing/policy.fari) require a full matched window for displacement. |
| [Curiosity](../curiosity/results/score.json) | Trials found 255/256 improved outsiders vs 67 greedy. Exploration cost accuracy on stable streams. | `Reader` seals choices before feedback and grades only consulted sources. Keep the [original frequency sweep](../curiosity/router.fari) as a control. |
| [Budget](../budget/results/score.json) | Prioritizing risk beat rotation by 1.33 points. Skipping probes won on short-run accuracy. | [Risk priorities](../routing/priority.go) share one probe across eight topics. [Original allocator](../budget/budget.fari). |
| [Horizon](../budget/results/horizon.json) | Stopping forced visits after 96 rounds overtook skipping at round 150. Continuous exploration finished lower. Changes were early and persistent. | `Reader` ends mandatory probing at 96 rounds after warmup. Retain [stop and continuous controls](../budget/horizon.fari). |
| [Renewal](../renewal/results/score.json) | In repeatedly changing worlds alarms reached 83.21% vs 76.18% for stopping. Silent gains remained hard to see. | `Alarm` uses [error debt](../renewal/controller.fari), limited bursts and cooldowns. |
| [Intrinsic](../intrinsic/results/long-score.json) | Lifetime counts detected 1,085/3,746 improvements vs 546 for alarms. | `Lifelong` uses the [longer horizon](../intrinsic/interest.fari) with shrinkage and sparse-cell suppression. |
| [Targeting](../targeting/results/score.json) | 1,258 prior misses recovered and 136 successes lost. Accuracy fell with randomly changing recipients. | `Targeted` preserves [conditional revisits](../targeting/rank.fari) as a comparison policy. |
| [Adaptive](../adaptive/results/score.json) | Across both switching orders 47,305 extra correct forecasts out of 40,960,000 vs the equal blend. Adoption fell from 49.94% to 48.53%. Equal blend also won on constant recurring worlds. | `Adaptive` mixes [two frozen estimates](../adaptive/adapt.fari) using private evidence. Keep `FixedHalf`, `FixedRandom` and `FixedRecurring` for comparison. |
| [Library handoff](../cogito/books/results.json) | A fresh reader matched live recall at 1, 1,000 and 10,000 books. Eight-word cues returned 60 wrong locations at the largest size. | [Store verified pages](../cogito/books/README.md) separately from predictive counts. |
| [Passage selection](../cogito/books/extension.json) | Rarest aligned phrases found 9,850 of 10,000 continuations on a second set of starts. All 150 remaining probes abstained. | [Bound candidate reads](../cogito/books/search.go) and check the original bytes. These are literal quotations. |
| [Cross-book comparisons](../cogito/books/connect/results.json) | Seven words per book yielded 17 complete answers in 24 trials. Thirteen used every marked location. | [Separate search from reader context](../cogito/books/connect/README.md). The search had a written clue per fact. |
| [Units and dates](../cogito/books/connect/follow.json) | Matching units improved one-number answers on 12 new questions from seven to nine. Exact address matches fell by one. | Preserve [both rankings](../cogito/books/connect/follow-routes.json) and test fresh books. |
| [Missing writers](../cogito/books/connect/controls.json) | Removing a required writer left two complete answers in 56 trials. The reader abstained 12 times. | [Check missing inputs](../cogito/books/connect/trial/reduce.go) before comparing values. A plausible substitute can still slip through. |
| [Shared authorship records](../cogito/books/connect/cards/results.json) | After the host recognized birth notices, six of eight stored answers matched exactly. The reader returned one exact answer. | [Inspect both source books](../cogito/books/connect/cards/room.json) and keep generated answers separate from stored evidence. |
| [Planning from the question](../cogito/books/connect/ask/results.json) | Qwen3 4B wrote free-form queries and got at most 5/36 complete answers. The assisted control got 30/36. | [Check the cost of planning](../cogito/books/connect/ask/protocol.md) alongside the prompt and keep the clue source explicit. |
| [Property lookup](../cogito/books/connect/ask/alias-validation-results.json) | The shortest 4B input used 29 median tokens, with 7/12 complete answers and 5/12 at every marked address. | [Compare identical plans](../cogito/books/connect/ask/validation-results.json) before and after translating property names. Default units can mislead. |
| [Learning a vocabulary](../cogito/books/connect/learn/training.json) | Five writers proposed terms from 136 verified passages. Of 136 suggestions, 91 were usable literal words. Even a copied word can refer to the wrong property. | [Count distinct sources](../cogito/association/README.md) and keep suggestions separate from observations. |
| [Trust on new books](../cogito/books/connect/learn/results.json) | Of 30 questions, 11 were answered, ten correctly. Repeated words without model suggestions led to the same releases. | [Fit trust](../cogito/reliability/README.md) on prior cases. [Check the resulting plan](../cogito/books/connect/learn/README.md) independently of the strength of its passages. |

## Coordinating learned rooms

The [Memoria runtime trial](../engine/lab/README.md) tested 54 notes over
two intakes. The [coordinator](../engine/lab/frozen/history.json) left
each note in its own room. A [fresh reader](../engine/lab/results.json)
got 14/30 with those labels, 0/30 with the contents shuffled and 23/30
with flat search. No comparison cited both required sources correctly.
Use [catalog grants](../engine/catalog/README.md) for trusted boundaries.
Treat learned rooms as search suggestions. Check every required operand
before accepting a comparison.

In the [follow-up](../engine/lab/adapt/README.md), a trusted host supplied
ordered source IDs for practice misses. The [reworded trial](../engine/lab/adapt/paraphrase/results.json)
recovered both notes on 27/32 questions with either learned or fixed
links and 15/32 with flat search. The [new intake](../engine/lab/adapt/challenge/results.json)
gave 14/20, 14/20 and 3/20 respectively. Neither reader produced an
exact two-source answer with both citations on that intake. Treat links
as retrieval aids. Keep citations and exact units when verifying answers.
Use [adaptive.Learn](../engine/adaptive/learn.go) only with independently
resolved source pairs. A model answer alone cannot authorize a correction.

## Choosing a reader

For complete matched feedback use one `routing.Ledger` per room and reader. `Observe(topic, priorRowCount, grades)` takes a complete row of independently resolved results. The first row fixes the topic's sources. The caller deduplicates events and persists the ordered rows and incumbent. `Choose(topic, ids, 8, incumbent, 2)` applies the last-eight guard. Pass an empty incumbent and zero margin for plain ranking. Width zero uses lifetime counts. Up to 128 topic and source pairs fit in one ledger. A wider deployment needs separate scopes.

For feedback only on selected sources, use `routing.LoadTables(os.DirFS(root))` with the Memoria repository root. [Only four training files](../routing/tables.go) are read and each digest is checked. Share the returned tables and call `tables.NewReader(routing.Adaptive)` per independent room. Keep eight stable topics with four stable source slots per topic. One owner calls `round, err := reader.Open()` and sends `round.Sources` before any results arrive. After all eight verified grades are available call `reader.Resolve(round, hits)` with an `[8]bool`. Check errors at every step. Never substitute false for an unavailable result. `Fork` creates an independent in-memory copy between rounds. The reader has no durable state of its own.

The first 64 rounds sample each slot evenly. The next 96 each include a probe. Later, accumulated errors preempt voluntary trials. A voluntary trial stops on failure, promotion or exhaustion. In adaptive mode a source contributes one vote at 59 successes in 64 consultations and must drop to 52 or fewer before voting again. Evidence decays every 64 rounds. `Weight` gives the recurring component in units of 1/2,000. It has no probability calibration.

## Replaying the decision boundary

```sh
make verify
go test -race -short ./...
go test -count=1 -v ./routing -run TestAdaptivePanel -args -full-panel
(cd routing && faric go -package rules policy.fari | cmp - internal/rules/policy_gen.go)
```

Ordinary tests replay six handoff variants on each of two 1,152-case panels, rebuild the [frozen trust policy](../trust/results/ledger.json), exercise counterexamples and check the first adaptive network. The full [held-out replay](../routing/replay_test.go) reconstructs 256 networks × four schedules × seven policies. It checks the archived trace digest over selections, probes, selected grades and applicable weights, including warmup. This covers 573,440,000 scored decisions. Evaluation calendars and unselected grades exist only in the test simulator. The comparison checks behavior against recorded evidence. It does not estimate new performance or rerun earlier model studies.

[Fari 4](../routing/policy.fari) supplies the pure thresholds. Regenerate the [checked-in Go](../routing/internal/rules/policy_gen.go) with `faric go -package rules policy.fari` from `routing` after editing them. The Go reader maintains mutable state. Historical stateful Fari studies and their saved artifacts stay intact.
