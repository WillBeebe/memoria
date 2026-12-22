<p align="center"><img src="assets/memoria.svg" alt="Memoria" width="72" height="72"></p>

<h1 align="center">Memoria</h1>

<p align="center">
  <em>me·mo·ri·a</em> (Lat. “memory”) — <strong>I remember the slowdown. I don't remember what you said.</strong><br />
  Catena’s core predictive memory layer: content-addressed SHA-256 count snapshots, adaptive edge pruning (<code>3B -> 308.87M</code>), durable <code>memoria-metrics-v1</code> frames, and strict zero-authority advisory boundaries.
</p>

<p align="center">
  <a href="https://fari.fyi/memoria/">Website</a> ·
  <a href="https://fari.fyi/memoria/engineering.html">Blueprints (4 Plates)</a> ·
  <a href="https://fari.fyi/memoria/replay.html">Interactive Replay</a> ·
  <a href="docs/advisory-boundary.md">Advisory Invariant</a> ·
  <a href="docs/usage.md">Usage Guide</a> ·
  <a href="AGENTS.md">Agent Guide</a> ·
  <a href="LICENSE">Apache-2.0</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/stack-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/stack-light.svg">
    <img src="assets/stack-light.svg" width="840" height="176" alt="Memoria — the moon rises over a still lake. Ripples mark an advisory forecast.">
  </picture>
</p>

> [!NOTE]
> **06 · Catena 1.0 Core Predictive Memory** · **[Apache-2.0](LICENSE)** · Pure Go `1.26+` stdlib (zero third-party deps in `go.mod`) + Fari 4 policies. Offline verification via `make verify` and `go test -race -short ./...` with zero GPU or network calls.

---

## The Memoria Advisory Invariant

> **Memoria Advisory Invariant:** Keep Memoria strictly advisory and content-addressed (versioned SHA-256 count snapshots that guide ordering, routing, and probe budgets), while **Nexum**, **Fides**, **Speculum**, and **Comlink** keep cryptographic authority, verification, and zero-transcript isolation untouched.
>
> 1. **Zero authority:** Never grants permissions, issues/revokes Nexum `TaskLease`s, overrides `WitnessReview` or Accords, alters `GoalPlan` DAGs, authorizes Comlink calls, or mutates frozen weights.
> 2. **Zero transcripts &amp; stream isolation:** Bounded discrete outcomes and metadata only; forecasts (`handoff/votes.fari`) never re-enter observed rooms (`tell-abc-v1`).
> 3. **Fail-safe abstention:** Unpinned, missing, stale, tampered (SHA-256 mismatch), noncanonical, or tied state abstains cleanly without falling back to mutable `<room>/current`.

## Core Engineering Packages &amp; Benchmarks

| Component / Package | Role | Key Numbers &amp; Guarantees |
| :--- | :--- | :--- |
| **Count Bank** ([`shared.fari`](shared.fari), [`bank/`](bank/)) | Immutable `<sha256>.json` (`<= 4,096 B`) + sorted `.ids`, atomic `.publishing` lock + `fsync`, pin-only `bank.Open` (ignores `current`). | `27` cells (`9` contexts × `3` symbols), `12` events/writer, max `1,000,000` writers; `416` verified snapshots offline. |
| **Adaptive Pruning &amp; Async Clocks** ([`speculate/`](speculate/), [`pulse/`](pulse/), [`neighborhood/`](neighborhood/)) | Sleeping observers compare neighbor progress against stored forecasts; independent per-neighborhood evidence clocks. | `3B -> 308.87M` edges (`-89.704%`), frontier `2,001 -> 198`, `99.9938%` mass, `99.99442%` asleep, `999/1,000` caught; `-76.15%` time on `4,194,304` jobs. |
| **Fari 4 Routing &amp; Precision** ([`routing/policy.fari`](routing/policy.fari), [`precision/policy.fari`](precision/policy.fari)) | Pure Fari 4 refrains (`consult`, `switch_source`, `next_stage`, `restart`, `continue_trial`) + adaptive `0..5` decimal precision (`Auto`). | `4` SHA-256-pinned training tables; sealed 8-topic rounds; Qwen 8B `169/256` (5dp == 0dp padded), Fari counter `191/256`. |
| **Durable Metrics Ledger** ([`metrics/frame.go`](metrics/frame.go)) | Driver-free Go stdlib `memoria-metrics-v1` canonical wire frame with closed allowlist. | `<= 16 KiB` cap, `9` disjoint histogram buckets, `4` root elapsed/rework buckets (`UnknownBucket=3`), overflow-checked `uint64` merges. |
| **Shared Experiment Catalog** ([`lessons/`](lessons/)) | Cross-repo verified evidence registry across Memoria, Cogitamus, and Nectere (`lessons/policy.fari`). | Returns `Withhold` on missing/mismatched digests, cross-room queries, or active holds. |

## Memory experiments

The [Memoria engine](engine/README.md) assigns each worker a view of selected rooms.
The [first study](engine/lab/README.md) compares those views with flat search.
In the [adaptation study](engine/lab/adapt/README.md), both fixed and learned links
retrieved both notes on 14 of 20 new questions, compared with 3 for flat search.
No answer combined the exact text with both required citations.

The [Vinyl router](cogito/README.md) uses the Nectere graph to direct 96 shuffled
measurements to the same 24 rooms as the original musical score.

## Live Catena Ecosystem Integrations

| Companion Layer | Package | Strictly Advisory Scope |
| :--- | :--- | :--- |
| **Nectere (04)** | `nectere/internal/memrouting` | Opt-in domain routing, Fari 4 `SwitchSource` shift guard, curiosity probes, mesh partner recall (`SealSnapshot` / `RecoverLock`). Subordinate to `ExplicitModelPin` and quota gates. |
| **Comlink (01)** | `comlink/internal/relayhealth` | Metadata-only relay health ranking from bounded `delivery.Envelope` outcomes; rejects any payload carrying speech or ciphertext (`Event.Text != ""`). |
| **Cogitamus (05)** | `cogitamus/handoff` | Isolated `cogitamus-votes-v1` teacher vote bank packed into 1 Ed25519 Fari frame (`+39.41 pp` lift at `T = 8.0`; `1,152/1,152` tamper abstention). |

## Engineering Blueprints (`CAT-MEM-001`..`004`)

| Plate | Drawing Title | Focus |
| :--- | :--- | :--- |
| **`CAT-MEM-001`** | SHA-256 Count Bank &amp; Pin-Only Reader | `Contribution` decode, `.publishing` lock + `fsync`, `tell-abc-v1`, Design B pin-only `bank.Open` &amp; fail-closed tamper checks |
| **`CAT-MEM-002`** | Adaptive Pruning &amp; Async Neighborhoods | `3B -> 308.87M` edge pruning, `99.99442%` asleep wake gate, `-76.15%` async clocks, 4-level distant-peer checks &amp; 12-path beam |
| **`CAT-MEM-003`** | Fari 4 Routing &amp; Precision Policies | Pure Fari 4 `routing/policy.fari`, pinned training tables, `precision/policy.fari`, and `handoff/votes.fari` forecast isolation |
| **`CAT-MEM-004`** | Ecosystem Boundary &amp; Metrics v1 | Hard cryptographic authority firewall (`Nexum`/`Fides`/`Speculum`/`Comlink`), Nectere/Comlink/Cogitamus bridges &amp; `memoria-metrics-v1` |

## Try It Locally (Go 1.26+, Zero External Deps)

```sh
git clone https://github.com/WillBeebe/memoria.git
cd memoria
make verify
go test -race -short ./...
```

<details>
<summary><strong>Studies &amp; Interactive Replays Index (8 studios + 29 guides)</strong></summary>

- **Interactive Replays:** [Core Replay](https://fari.fyi/memoria/replay.html) · [Sleeping Neighborhoods](https://fari.fyi/memoria/speculate.html) · [Async Curiosity](https://fari.fyi/memoria/pulse.html) · [Recursive Neighborhoods](https://fari.fyi/memoria/neighborhood.html) · [Remembering Peers](https://fari.fyi/memoria/partners.html) · [Consilium](https://fari.fyi/memoria/balance.html) · [Selective Consultation](https://fari.fyi/memoria/invite.html) · [Engineering Blueprints](https://fari.fyi/memoria/engineering.html)
- **Core Guides &amp; Transfer:** [Advisory boundary](docs/advisory-boundary.md) · [Usage](docs/usage.md) · [Precision](docs/precision.md) · [Numeric handoff](docs/handoff.md) · [Composition](docs/composition.md) · [Retrieval](docs/retrieval.md) · [Twelve paths](docs/twelve.md) · [DeepSeek vs Qwen](docs/flash.md)
- **Trust, Domains &amp; Curiosity:** [Trust](trust/README.md) · [Domains](domains/README.md) · [Shift](shift/README.md) · [Curiosity](curiosity/README.md) · [Budget](budget/README.md) · [10,000 rounds](budget/long-run.md) · [Renewal](renewal/README.md) · [Intrinsic](intrinsic/README.md) · [Targeting](targeting/README.md) · [Adaptive](adaptive/README.md) · [Local trust](localtrust/README.md) · [Domain links](links/README.md) · [Recall](recall/README.md) · [Local curiosity](local/README.md) · [Efficiency](efficiency/README.md)

</details>

---

## Part of the Catena Ecosystem

[Catena](https://catena.fyi/) · [Nectere](https://nectere.fyi/) · [Cogitamus](https://cogitamus.fyi/) · [Fari / faric](https://fari.fyi/) · [Comlink](https://comlink.fyi/) · [Nexum](https://nexum.fyi/) · **[Memoria](https://fari.fyi/memoria/)** · [Eventum](https://eventum.fyi/)
