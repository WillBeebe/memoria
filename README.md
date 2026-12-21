<p align="center"><img src="assets/memoria.svg" alt="Memoria" width="72" height="72"></p>

<h1 align="center">Memoria</h1>

<p align="center">
  <em>me·mo·ri·a</em> (Lat. “memory”) — Shared predictive memory for Fari agents.<br />
  <strong>I remember the slowdown. I don't remember what you said.</strong>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/stack-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/stack-light.svg">
    <img src="assets/stack-light.svg" width="840" height="176" alt="Memoria — the moon rises over a still lake. Ripples mark an advisory forecast.">
  </picture>
</p>

A new agent starts its first shift. Somewhere else, other agents have seen this pattern before. Memoria shares what they counted, without passing along a conversation transcript.

*You may want to take a look.* That’s where the forecast stops. Memoria can suggest a closer look, but it can’t reassign work or approve it.

<p align="center">
  <a href="https://fari.fyi/memoria/">Website</a> ·
  <a href="https://fari.fyi/memoria/replay.html">Interactive Replay</a> ·
  <a href="docs/usage.md">Usage Guide</a> ·
  <a href="docs/advisory-boundary.md">Advisory Boundary</a> ·
  <a href="https://catena.fyi/engineering.html">Blueprints</a> ·
  <a href="https://catena.fyi/">Catena</a> ·
  <a href="https://fari.fyi/">Fari</a> ·
  <a href="https://github.com/WillBeebe/catena/blob/main/ROADMAP.md">Roadmap</a> ·
  <a href="AGENTS.md">Agent Guide</a>
</p>

> [!NOTE]
> **Research Satellite** · **[Apache-2.0](LICENSE)** · Offline verification uses Go `1.26+`, Python `3.11+`, and `make` without external network access or GPU inference. Models stay frozen; experimental predictions have not received an independent third-party audit.

<details>
<summary><strong>Studies & Experiment Index (29 guides & replays)</strong></summary>

- **Core guides & transfer:** [Advisory boundary](docs/advisory-boundary.md) · [Reader and publisher guide](docs/usage.md) · [Precision study](docs/precision.md) · [Numeric handoff](docs/handoff.md) · [Multi-step predictions](docs/composition.md) · [Memory retrieval](docs/retrieval.md) · [Twelve paths](docs/twelve.md) · [DeepSeek comparison](docs/flash.md)
- **Trust, domain links & curiosity:** [Contributor trust](trust/README.md) · [Domain expertise](domains/README.md) · [Dynamic expertise](shift/README.md) · [Selective feedback](curiosity/README.md) · [Exploration budgets](budget/README.md) · [10,000 rounds](budget/long-run.md) · [Repeated changes](renewal/README.md) · [Intrinsic curiosity](intrinsic/README.md) · [Targeted revisits](targeting/README.md) · [Adaptive curiosity](adaptive/README.md) · [Trust by domain](localtrust/README.md) · [Learning domain links](links/README.md) · [Remembering former partners](recall/README.md)
- **Neighborhoods & selective consultation:** [Learning who to ask](neighborhood/partners/README.md) · [Local exploration and Consilium](neighborhood/partners/balance.md) · [Selective consultation](neighborhood/partners/invitation.md) · [Recursive neighborhoods](neighborhood/README.md) · [Sleeping neighborhoods](speculate/README.md) · [Asynchronous curiosity](pulse/README.md) · [Local curiosity](local/README.md) · [Evidence on demand](efficiency/README.md)

</details>

Memoria is Latin for *memory* or *remembrance*. An agent records outcomes, a publisher combines them into a versioned snapshot, and another agent can read it in a fresh process. The durable record contains counts. A small reader can request whole percentages while a second reader uses five decimals from the same snapshot.

This experimental release predicts the next symbol in a three-symbol game. The previous two symbols select one of nine contexts. Each room keeps its own 27 counters. It works offline, without model downloads or API keys.

## Try it in a minute

Use Go 1.26 or later. The native bank, command and offline replay use the Go standard library. The Go code implements the [Fari bank](shared.fari) and [precision rules](precision/policy.fari) directly. Source pins and snapshot tests check compatibility.

```sh
git clone https://github.com/WillBeebe/memoria.git
cd memoria
make verify
pool=$(mktemp -d)
awk 'BEGIN {printf "{\"id\":\"alice\",\"events\":["; for(i=0;i<12;i++) printf "%s[\"ABB\",\"C\"]", i?",":""; print "]}"}' |
  build/memoria learn "$pool" example > "$pool/alice.jsonl"
build/memoria publish "$pool" example initial < "$pool/alice.jsonl"
build/memoria predict "$pool" example CABB --decimals auto
```

The last command starts a fresh reader. It sees the suffix `BB`, finds twelve observations of `C`, and returns `"prediction":"C"`. Try `CAA` instead. With no observations for `AA`, the reader abstains.

## What lives here

| Part | Job |
| --- | --- |
| [Advisory boundary](docs/advisory-boundary.md) | Codify the Memoria Advisory Invariant, Catena authority matrix, SHA-256 snapshot contract and fail-safe abstention rules. |
| [Fari bank](shared.fari) | Learn outcomes, merge bounded contributions, freeze a snapshot and forecast. |
| [Fari precision policy](precision/policy.fari) | Round percentages or choose the fewest places that preserve a unique leader. |
| [Go publisher](bank/publish.go) | Validate a contribution, reject duplicate IDs and stale writes, and publish a SHA-256 version. |
| [Experiments](docs/experiments.md) | Rebuild synthetic populations and check stored model decisions without inference. |
| [Study audit and routing](docs/retention.md) | Reuse trust, guarded switching and adaptive probes from [Go](routing) and [Fari](routing/policy.fari). |
| [Shared experiment memory](lessons/README.md) | Search findings, verify evidence and check study coverage across Memoria, Cogitamus and Nectere with [Go](lessons) and [Fari](lessons/policy.fari). |
| [Teacher transfer](docs/precision.md#can-a-larger-model-write-for-a-smaller-reader) | Test a separate library of predictions from a larger model. |

[Fari](https://github.com/WillBeebe/fari) supplies the language and compiler. [Nectere](https://github.com/WillBeebe/nectere) can coordinate the processes. Memoria owns the memory format, operating instructions and experiments. Nectere’s signed collaboration notes and Fari’s execution timelines have separate purposes.

## What transferred?

Across 256 held-out decisions in 32 synthetic rooms, a frozen Qwen3 8B 4-bit reader got **93** right with only the sequence, **155** with percentages from 4,096 simulated contributors per room and **88** with another room’s percentages. The Fari counter alone got **191**. When the rule changed, the same evidence hurt accuracy.

The [follow-up study](docs/precision.md) separates extra information from extra digits. On 42 covered cases, the 8B reader scored 17 from 14B votes and 34 from observed frequencies shown to two decimals. These are small, task-specific experiments. Models stay frozen. Keep predictions separate from verified outcomes and recheck the population when conditions change.

### Can an 8B inherit a 14B library?

The [numeric handoff](docs/handoff.md) combines the student's first-token scores with a Fari vote bank. We ran 9,216 teacher predictions across two independent sets of rooms. In validation the adjusted system got **828 of 1,152** right, compared with 337 for the bare 8B and 824 for direct teacher lookup. The 8B changed only four of the teacher's choices. The gain comes largely from retrieval. [Try a recorded decision](docs/handoff.md#try-one-handoff) or run `make handoff` without a GPU.

### Can the reader combine multiple memories?

In [the route experiment](docs/composition.md), Qwen3 14B forecast only individual transitions. A fresh 8B given all three maps chose the correct final letter 33.3% of the time in one pass. Asked to complete a chain of arrows, it reached 97.4%. On a follow-up with new map structures, the 8B got every step right on **627/648 routes (96.8%)**. This measures the most likely route. Random outcomes are harder to predict. Run `make compose` to replay 1,728 original cases and both 648-case follow-ups.

### Can the reader find the relevant memories?

We [gave a fresh 8B a 4,096-card library](docs/retrieval.md) and asked it to find three connected records. On the final 128 searches it found 34 complete paths with the original clues and 61 when we reworded them. Given those 61 correct paths, the reader got every reasoning step right on 179 of 183 attempts. Across all searches, 179 of 384 attempts succeeded end to end. Run `make retrieve` for offline verification and `make legacy-verify` for the interactive `build/Retrieve.html`.

### Can the reader recover from a wrong turn?

[Memoria now explores up to twelve paths concurrently](docs/twelve.md) and can reopen a saved branch when new evidence contradicts an earlier choice. On 128 new searches with reworded clues it recovered 62 paths with one choice, 65 with twelve choices alone and 108 with twelve choices plus simulated shipping receipts. Three paths with backtracking and the same receipts also reached 108. Run `make beam` and [try the interactive search CLI](beam/README.md).

### What happens with a different reader?

[DeepSeek Flash and Qwen3 8B](docs/flash.md) answered 277 matched prompts each. DeepSeek found 128/128 routes without receipts and 109/128 with simulated receipts. The controller sometimes overruled a correct prediction. Qwen was sensitive to the output format. Run `make flash` to replay the two scoring rules offline or `make legacy-verify` to build `build/Flash.html`.

[Contributor trust](trust/README.md) lets each reader learn how much to rely on a source. On 128 new reworded routes with one simulated report, Qwen improved from 99 to 107 and DeepSeek from 111 to 128. DeepSeek learned to ignore the report. Separately, Qwen reached 128 with DeepSeek’s saved suggestions on those clues and 101 on the original wording. This replay uses the more permissive follow-up scoring. Run `make trust` offline, or `make legacy-verify` to build `build/Trust.html`.

[Domain expertise](domains/README.md) records which contributors have earned trust on each topic. On 288 new synthetic forecasts, cold Qwen3 8B chose the specialist 100 times from a full table and 279 times when it first identified the topic and then saw that row. With one Qwen topic call and a Fari lookup, Memoria selected 281 specialists and got 252 forecasts right. Run `make domains` offline or open `build/Domains.html` after `make legacy-verify`.

[Dynamic expertise](shift/README.md) keeps the latest outcomes alongside lifetime counts. With the most recent 16 outcomes per source, cold Qwen3 8B needed a median of 13 resolved events to follow a specialty change, seven to leave a failing specialist for the best alternative and 16 to return after recovery. The test required three consecutive correct choices and measured false redirects on unchanged streams. Run `make shift` or build `build/Shift.html` with `make legacy-verify`.

[Selective feedback](curiosity/README.md) lets a reader grade just the contributor it consulted. On 256 new networks where the incumbent stayed reliable, a Fari trial every eight rounds rediscovered an improved outsider in 255. A greedy reader did so in 67. Exploration cost accuracy when skills stayed fixed. Run `make curiosity` offline or open `build/Curiosity.html` after `make legacy-verify`.

[Exploration budgets](budget/README.md) lets eight topics share one probe per round. On a fresh simulation, prioritizing the highest predicted error risk beat rotation by 1.33 percentage points. For a silent improvement, this strategy adopted the better source in 243 of 512 cases versus 133 without probes. Skipping probes still gave the best average accuracy over 96 rounds. Run `make budget` offline or open `build/Budget.html` after `make legacy-verify`.

[Continuing to 10,000 rounds](budget/long-run.md) reversed that ranking for one strategy. A reader that stopped forcing visits after 96 rounds overtook the no-probe reader at round 150 and stayed ahead through the end, 78.73% to 78.50%. Continuous risk-directed exploration reached 74.48%. All changes happened early and persisted. Run `make horizon` for the full experiment or open `build/Horizon.html` after `make legacy-verify`.

[Repeated changes](renewal/README.md) tests whether the reader can decide when to start exploring again. With 16 hidden changes over 10,000 rounds, a Fari rule that reacted to accumulated mistakes reached 83.21% accuracy across changing worlds. Stopping after 96 rounds reached 76.18%. The rule rarely noticed an outsider quietly improving. Run `make renew` or open `build/Renewal.html` after `make legacy-verify`.

[Intrinsic curiosity](intrinsic/README.md) learns when to revisit a contributor even while the leader is doing well. In a fresh simulation, a reader using lifetime counts adopted 1,085 of 3,746 neglected sources after they quietly improved, versus 546 for the error alarm alone. Accuracy across changing environments rose from 82.78% to 83.19%. Run `make intrinsic` or open `build/Intrinsic.html` after `make legacy-verify`.

[Targeted revisits](targeting/README.md) learn which discarded contributor to try next. In new simulations the reader recovered 1,258 of 2,635 previous misses and lost 136 earlier successes. Overall accuracy rose slightly when the same sources could improve repeatedly. It fell when recipients changed at random. Run `make targeting` or open `build/Targeting.html` after `make legacy-verify`.

[Adaptive curiosity](adaptive/README.md) changes how much prior expertise matters when the pattern shifts. In 256 simulated networks with two hidden switches, the adaptive reader made 47,305 more correct forecasts than the best fixed blend tested across both orders. The equal blend did slightly better when the same contributors always improved. Run `make adaptive` or open `build/Adaptive.html` after `make legacy-verify`.

[Trust by domain](localtrust/README.md) lets related topics share evidence when other domains change in the opposite direction. In simulation both changing domains favored their correct rules together in 261 of 512 cases. Accuracy improved over the earlier global reader under opposite shifts, but fell when all domains changed together. Run `make localtrust` or generate `build/DomainTrust.html` with `node localtrust/view.cjs` and the Fari compiler.

[Learning domain links](links/README.md) hides which domains should exchange evidence. In a synthetic prediction task the reader connected, separated and reconnected 1,937 of 2,048 eligible pairs. It beat a frozen map by 1.273 percentage points. Strong fixed strategies won when every domain moved together or all moved independently. Run `make links` or generate `build/Links.html` with `node links/view.cjs` and the Fari compiler.

[Remembering former partners](recall/README.md) tests whether fresh evidence can safely reopen a previously trusted link in 20 decisions. Compare one feedback stream with extra synthetic peer tasks, including stale, partial and short-lived returns. Run `make recall` or generate `build/Recall.html` with `node recall/view.cjs` and the Fari compiler.

[Learning who to ask](neighborhood/partners/README.md) gives each group one question and 120 potential peers. On eight simulated networks a fresh reader chose a useful partner on 1,013 of 1,024 first choices. When partners changed, a frozen directory quickly lost its advantage. [Watch the recovery](https://fari.fyi/memoria/partners.html) or run `make partners`.

[Local exploration and Consilium](neighborhood/partners/balance.md) measures what happens when two regions trade patterns. On fresh streams the responsive solo reader caught 101 more incidents than fixed spacing and 74 more than two specialists. Run `make balance` to replay both panels.

[Selective consultation](neighborhood/partners/invitation.md) lets neighborhoods learn when to invite a second strategist. Reusing an order saved 96.33% of consultations on the follow-up with identical choices. Learned gates spent fewer calls but failed to beat both controls. [Compare the paired decisions](https://fari.fyi/memoria/invite.html) or run `make invite`.

[Recursive neighborhoods](neighborhood/README.md) predicts what a whole neighboring group will do. On 3,200 fresh scattered slowdowns, asking one peer when a report lacked local support raised detection from 135 to 3,200. The root also woke in 5 of 28,800 ordinary windows. [Compare the routes](https://fari.fyi/memoria/neighborhood.html) or run `make neighborhood` with Go 1.26+.

[Sleeping neighborhoods](speculate/README.md) follows 1,000 signals for 1,000 steps each. An observer compares its neighbor’s progress with a prediction stored in Memoria. Across 100 sparse simulations, the short forecast flagged 999 of 1,000 slowdowns and raised 529 alerts in 99,000 unchanged cases. [Trace a wake event](https://fari.fyi/memoria/speculate.html) or run `make speculate` with Go 1.26+.

[Asynchronous curiosity](pulse/README.md) gives each neighborhood its own evidence clock. In a replay with delayed service, independent clocks finished the same 4,194,304 jobs in 76.15% less simulated time. The adaptive reader slept 69.75% of the time and spent 4.09 tasks per neighborhood per tick. [Try the interactive comparison](https://fari.fyi/memoria/pulse.html) or run `make pulse` with Go 1.26+.

[Local curiosity](local/README.md) lets a relationship request evidence from its immediate neighbors. The reader averaged 13.99 peer tasks per round. When one pair returned while three links broke, it reconnected in a median 26 rounds. A return without other changes took 63 rounds. Try the offline graph in `build/Local.html` after running `node local/view.cjs` with the Fari compiler. Run `make local` to replay the experiment.

[Evidence on demand](efficiency/README.md) varied the number of simulated peer tasks from 32 to 96. Across three scenarios the reader requested 73% fewer tasks than fixed 128. When all partnerships returned together, both readers reconnected in a median 17 rounds. The adaptive reader was slower when just one pair returned. Run `make efficiency` or generate `build/Efficiency.html` with `node efficiency/view.cjs` and the Fari compiler.

## Reproduce the experiments

Run `make test` and `make replay` for the native core. The replay verifies 416 pilot, confirmation and scale snapshots, recorded forecasts and aggregate scores. Run `make verify` to also build the CLI, run static checks and generate `build/replay.fari`. Existing rooms and version pins work unchanged.

### Archived research and website tooling

For the optional historical research suite and web build, use Node 22+, Python 3.11+, Go 1.26+, make and a sibling checkout of the [tested Fari revision](https://github.com/WillBeebe/fari/tree/2c2409cee79098c726e37701ce13e00372a159b5). From the Memoria root, if you do not already have Fari installed, run

```sh
git clone https://github.com/WillBeebe/fari.git ../fari
git -C ../fari checkout --detach 2c2409cee79098c726e37701ce13e00372a159b5
make -C ../fari/games/tell build/faric
make legacy-verify
```

Alternatively, set `FARIC` to an existing compiler’s absolute path. Verification regenerates all 18 runtime modules, compares them byte for byte, checks saved results and builds the interactive replay under `build/`. It requires no GPU. See [AGENTS.md](AGENTS.md) for the maintenance workflow.

[Apache 2.0](LICENSE) · [Origin and attribution](NOTICE)

---

## Part of the Catena Ecosystem

[00 · Catena](https://catena.fyi/) · [01 · Comlink](https://comlink.fyi/) · [02 · Nexum](https://nexum.fyi/) · [03 · Fari / faric](https://fari.fyi/) · [04 · Nectere](https://nectere.fyi/) · [Engineering](https://catena.fyi/engineering.html) · [Collection](https://catena.fyi/#collection) · [Roadmap](https://github.com/WillBeebe/catena/blob/main/ROADMAP.md)
