<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/stack-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/stack-light.svg">
    <img src="assets/stack-light.svg" width="840" height="176" alt="Memoria. A pale moon over a still lake, with ripples spreading below it.">
  </picture>
</h1>

<p align="center">
  <em>me·mo·ri·a</em> (Lat. “memory”): <strong>I remember the slowdown. I don’t remember what you said.</strong><br />
  Shared memory for AI agents. It keeps counts of what happened and never what anyone said. It can offer a hint. It can’t make a decision.
</p>

<p align="center">
  <a href="https://fari.fyi/memoria/">Website</a> ·
  <a href="https://fari.fyi/memoria/engineering.html">Engineering</a> ·
  <a href="https://fari.fyi/memoria/engineering.html#loop">Thinking Loop</a> ·
  <a href="https://fari.fyi/memoria/replay.html">Interactive Replay</a> ·
  <a href="docs/advisory-boundary.md">Advisory Invariant</a> ·
  <a href="docs/usage.md">Usage Guide</a> ·
  <a href="AGENTS.md">Agent Guide</a> ·
  <a href="LICENSE">Apache-2.0</a>
</p>

> [!NOTE]
> **[v0.2.0](https://github.com/WillBeebe/memoria/tree/v0.2.0)** · **Layer 06 of Catena 1.0.1** (commit `8b7bb890`, alongside Nectere 2.0.0 and Fari 5.0.0) · **[Apache-2.0](LICENSE)** · Pure Go `1.26+` stdlib (zero third-party deps in `go.mod`; the optional [`mater/`](mater) adapter is its own module) + Fari 4 policies. Offline verification via `make verify` and `go test -race -short ./...` with zero GPU or network calls. No independent security audit has been completed yet.

---

## The Memoria Advisory Invariant

> **Memoria Advisory Invariant:** Keep Memoria strictly advisory and content-addressed (versioned SHA-256 count snapshots that guide ordering, routing, and probe budgets), while **Nexum**, **Fides**, **Speculum**, and **Comlink** keep cryptographic authority, verification, and zero-transcript isolation untouched.
>
> 1. **Zero authority:** Never grants permissions, issues or revokes Nexum `TaskLease`s, overrides `WitnessReview` or Accords, alters `GoalPlan` DAGs, authorizes Comlink calls, or mutates frozen weights.
> 2. **Zero transcripts and stream isolation:** Bounded discrete outcomes and metadata only; forecasts (`handoff/votes.fari`) never re-enter observed rooms (`tell-abc-v1`).
> 3. **Fail-safe abstention:** Unpinned, missing, stale, tampered (SHA-256 mismatch), noncanonical, or tied state abstains cleanly without falling back to mutable `<room>/current`.

## The thinking loop

After every turn, [Nectere 2](https://nectere.fyi/#loop) stops to ask what should happen next. It follows plain rules and never calls a model. Memoria can hand it a note: “here’s a tally you might want.” The loop checks the note before opening it. If anything looks off, it carries on without it. [Try spoiling one](https://fari.fyi/memoria/#loop).

In detail: the loop (`TurnLoop`) also runs on five non-turn triggers, the note is a `MemoriaPin`, and `MemoriaPin.ShouldAbstain` (`internal/turnloop/contract/snapshot.go`, `internal/turnloop/evidence/memoria_boundary.go`) abstains fail-closed whenever a pin is nil, has a blank room or bad 64-hex SHA-256, is untrusted, lacks a timestamp or positive `max_age` (`missing_evidence`), is future-dated or expired (`stale_authority`), or is tied (`no_change`). Reads are strictly by 64-hex digest (never `<room>/current`), capped at `4 MiB` and `256` aggregate records, and may only advise (`CallerMemoria` / `OpAdvise`); live leases, owner epochs, fences, and scopes stay with Nectere and Nexum. See [every check drawn as a phase of the moon](https://fari.fyi/memoria/engineering.html#loop).

## Core Engineering Packages &amp; Benchmarks

| Component / Package | Role | Key Numbers &amp; Guarantees |
| :--- | :--- | :--- |
| **Count Bank** ([`shared.fari`](shared.fari), [`bank/`](bank/)) | Immutable `<sha256>.json` (`<= 4,096 B`) + sorted `.ids`, atomic `.publishing` lock + `fsync`, pin-only `bank.Open(root, room, version)` (ignores `current`). | `27` cells (`9` contexts × `3` symbols), `12` events/writer, max `1,000,000` writers; `416` verified snapshots offline. |
| **Adaptive Pruning &amp; Async Clocks** ([`speculate/`](speculate/), [`pulse/`](pulse/), [`neighborhood/`](neighborhood/)) | Sleeping observers compare neighbor progress against stored forecasts; independent per-neighborhood evidence clocks (simulated benchmarks). | `3B -> 308.87M` edges (`-89.704%`), frontier `2,001 -> 198`, `99.9938%` mass, `99.99442%` asleep, `999/1,000` caught; `-76.15%` time on `4,194,304` jobs. |
| **Fari 4 Routing &amp; Precision** ([`routing/policy.fari`](routing/policy.fari), [`precision/policy.fari`](precision/policy.fari)) | Pure Fari 4 refrains (`consult`, `switch_source`, `next_stage`, `restart`, `continue_trial`) + adaptive `0..5` decimal precision (`Auto`). | `4` SHA-256-pinned training tables; sealed 8-topic rounds; Qwen 8B `169/256` (5dp == 0dp padded), Fari counter `191/256`. |
| **Durable Metrics Ledger** ([`metrics/frame.go`](metrics/frame.go)) | Driver-free Go stdlib `memoria-metrics-v1` canonical wire frame with closed allowlist. | `<= 16 KiB` cap, `9` disjoint histogram buckets, `4` root elapsed/rework buckets (`UnknownBucket=3`), overflow-checked `uint64` merges. |
| **Linked facts** ([`reach/`](reach/)) | A reader follows exact references one record at a time under a hard cap on reads. In v0.2.0, newer than the Catena 1.0.1 pin. | `64` reads: `16` linked records at `95%` or better in all five million-record trials; `17` in four of five. |
| **Shared Experiment Catalog** ([`lessons/`](lessons/)) | Cross-repo verified evidence registry across Memoria, Cogitamus, and Nectere (`lessons/policy.fari`). | Returns `Withhold` on missing/mismatched digests, cross-room queries, or active holds. |

## Memory experiments

The [Memoria engine](engine/README.md) assigns each worker a view of selected rooms.
It can export just those memories for another process. The [example](engine/example_test.go) shares a book index and one reader's progress while keeping another reader's progress private.
In the [first study](engine/lab/README.md), four Cogitos gave 54 mixed notes to a coordinator. A fresh reader queried Memoria over signed Fari on a local Comlink call from Nectere. It got 14 of 30 answerable questions right with learned labels and 23 with flat search. None of the ten two-note questions had a correct answer with both citations.
In the [adaptation study](engine/lab/adapt/README.md), both fixed and learned links
retrieved both notes on 14 of 20 new questions, compared with 3 for flat search.
A fresh Cogito gave 9 exact answers with either graph and 3 with flat search. No answer combined the exact text with both required citations.

The [Vinyl router](cogito/README.md) uses the Nectere graph to direct 96 shuffled
measurements to the same 24 rooms as the original musical score. A missing edge blocked the batch.

[A library from memory](cogito/books/README.md) follows one collection from 1 to 10,000 books. Fresh readers recovered every archived text. A separate native count room predicts word lengths. The study measures the cost of finding a passage when its address is unknown.

[How little context can a fresh reader use?](cogito/books/connect/README.md) Five writers share disjoint books. Compare 24 questions across 10,000 books, then inspect what happens when five local model writers extract authors and birthplaces from 32 selected passages.

[Can Cogito choose its own searches?](cogito/books/connect/ask/README.md) A fresh planner sees the question alone. Memoria searches the library and Fari chooses the answer. Compare 29 median input tokens with two longer prompts on the final 12 questions.

[Can Memoria learn the vocabulary and when to answer?](cogito/books/connect/learn/README.md) On 30 comparisons from 70 other books, the learned vocabulary produced 15 complete answers. The learned trust rule released 11 answers, ten correct. Counting repeated words without model suggestions yielded the same released answers.

## Live Catena Ecosystem Integrations

| Companion Layer | Package | Strictly Advisory Scope |
| :--- | :--- | :--- |
| **Nectere (04)** | `nectere/internal/memrouting` | Opt-in advisory domain routing, Fari 4 `SwitchSource` shift guard, curiosity probes, mesh partner recall (`SealSnapshot` / `RecoverLock`). Subordinate to `ExplicitModelPin` and quota gates. |
| **Comlink (01)** | `comlink/internal/relayhealth` | Metadata-only advisory relay health ranking from bounded `delivery.Envelope` outcomes; rejects any payload carrying speech or ciphertext (`Event.Text != ""`). |
| **Cogitamus (05)** | `cogitamus/handoff` | Isolated `cogitamus-votes-v1` teacher vote bank packed into 1 Ed25519 Fari frame (`+39.41 pp` lift at `T = 8.0`; `1,152/1,152` tamper abstention). |

## Engineering Reference (`CAT-MEM-001`..`004`)

| Plate | Drawing Title | Focus |
| :--- | :--- | :--- |
| **[`CAT-MEM-001`](https://fari.fyi/memoria/engineering.html#dwg-01)** | Count Bank &amp; Pin-Only Reader | `Contribution` decode, `.publishing` lock + `fsync`, `tell-abc-v1`, pin-only `bank.Open(root, room, version)` &amp; fail-closed tamper checks |
| **[`CAT-MEM-002`](https://fari.fyi/memoria/engineering.html#dwg-02)** | Adaptive Pruning &amp; Async Neighborhoods | `3B -> 308.87M` edge pruning, `99.99442%` simulated asleep wake gate, `-76.15%` async clocks, 4-level distant-peer checks &amp; 12-path beam |
| **[`CAT-MEM-003`](https://fari.fyi/memoria/engineering.html#dwg-03)** | Fari 4 Routing &amp; Precision Policies | Pure Fari 4 `routing/policy.fari`, pinned training tables, `precision/policy.fari`, and `handoff/votes.fari` forecast isolation |
| **[`CAT-MEM-004`](https://fari.fyi/memoria/engineering.html#dwg-04)** | Ecosystem Waterline &amp; Metrics v1 | Hard cryptographic authority waterline (`Nexum`/`Fides`/`Speculum`/`Comlink`), Nectere/Comlink/Cogitamus bridges &amp; `memoria-metrics-v1` |

## Try It Locally (Go 1.26+, Zero External Deps)

```sh
git clone https://github.com/WillBeebe/memoria.git
cd memoria
make verify
go test -race -short ./...
```

<details>
<summary><strong>Every study, replay and guide</strong></summary>

- **Interactive Replays:** [Core Replay](https://fari.fyi/memoria/replay.html) · [Sleeping Neighborhoods](https://fari.fyi/memoria/speculate.html) · [Async Curiosity](https://fari.fyi/memoria/pulse.html) · [Recursive Neighborhoods](https://fari.fyi/memoria/neighborhood.html) · [Remembering Peers](https://fari.fyi/memoria/partners.html) · [Consilium](https://fari.fyi/memoria/balance.html) · [Selective Consultation](https://fari.fyi/memoria/invite.html) · [Engineering](https://fari.fyi/memoria/engineering.html)
- **Core Guides &amp; Transfer:** [Advisory boundary](docs/advisory-boundary.md) · [Usage](docs/usage.md) · [Precision](docs/precision.md) · [Numeric handoff](docs/handoff.md) · [Composition](docs/composition.md) · [Retrieval](docs/retrieval.md) · [How many facts fit in one decision](reach/README.md) · [Twelve paths](docs/twelve.md) · [DeepSeek vs Qwen](docs/flash.md)
- **Trust, Domains &amp; Curiosity:** [Trust](trust/README.md) · [Domains](domains/README.md) · [Shift](shift/README.md) · [Curiosity](curiosity/README.md) · [Budget](budget/README.md) · [10,000 rounds](budget/long-run.md) · [Renewal](renewal/README.md) · [Intrinsic](intrinsic/README.md) · [Targeting](targeting/README.md) · [Adaptive](adaptive/README.md) · [Local trust](localtrust/README.md) · [Domain links](links/README.md) · [Recall](recall/README.md) · [Local curiosity](local/README.md) · [Efficiency](efficiency/README.md)

</details>

---

## Part of the Catena Ecosystem

[Catena](https://catena.fyi/) · [Nectere](https://nectere.fyi/) · [Cogitamus](https://cogitamus.fyi/) · [Fari / faric](https://fari.fyi/) · [Comlink](https://comlink.fyi/) · [Nexum](https://nexum.fyi/) · **[Memoria](https://fari.fyi/memoria/)** · [Eventum](https://eventum.fyi/)
