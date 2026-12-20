# Memoria Advisory Boundary & Snapshot Invariant

This document is the canonical specification for Memoria's advisory boundary across the [Catena](https://github.com/WillBeebe/catena/blob/main/ROADMAP.md) ecosystem. It defines what Memoria may advise on, what remains exclusively under cryptographic or operator authority, how SHA-256 snapshots are pinned and verified, and how callers must fail safe when memory is missing, stale, tied, or tampered.

## 1. Memoria Advisory Invariant

The ecosystem-wide architectural invariant is to **keep Memoria strictly advisory and content-addressed (versioned SHA-256 count snapshots that guide ordering, routing, and probe budgets), while Nexum, Fides, Speculum, and Comlink keep cryptographic authority, verification, and zero-transcript isolation untouched**.

> **Memoria Advisory Invariant:** Memoria outputs (forecasts, smoothed probabilities, domain/partner routing picks, curiosity probes, relay-health rankings, and teacher vote posteriors) are strictly advisory.
> 1. **Zero authority:** Memoria never grants permissions, issues or revokes Nexum `TaskLease`s, validates or overrides `WitnessReview` gates or Accords, alters signed `GoalPlan` DAGs, authorizes Comlink `dial`/`answer`/revocations, or mutates frozen model weights.
> 2. **Zero transcripts & observation separation:** Memoria accepts only bounded discrete outcomes and metadata; raw speech, transcripts, prompts, and test answers never enter snapshots, and forecasts/advice never re-enter observed outcome streams.
> 3. **Fail-safe abstention:** Unpinned, missing, stale, tampered (SHA-256 mismatch), noncanonical, or tied Memoria state must abstain without altering authoritative caller controls or baseline routing.

All companion integration documents (`nectere/docs/memoria-routing.md`, `comlink/docs/MEMORIA_ROUTING.md`, and `cogitamus/docs/memoria-handoff.md`) inherit this invariant without exception.

## 2. Authority vs. Advisory Matrix

Across the layers defined in [`catena/collection.json`](https://github.com/WillBeebe/catena/blob/main/collection.json), cryptographic authority and verification boundaries remain strictly separated from Memoria's subordinate advisory outputs:

| Catena Layer / Tier | Component | Authoritative State & Gates (Untouched) | Memoria Advisory Scope (Subordinate) |
| :--- | :--- | :--- | :--- |
| `01 · Transport` | **Comlink** | `X25519`/`HKDF-SHA256`/`AES-256-GCM`/`Ed25519` circuits, owner `admission.CallPolicy`, `answer` consent, `admission.db` revocations, RAM switch (`exchange/`), `delivery.Envelope` | Metadata-only relay health routing (`internal/relayhealth`, `adapter/relay_health.go`); zero speech or ciphertext visibility |
| `02 · Agreements` | **Nexum** | `TaskLease` generation fencing, `ArtifactStore` SHA-256 handoffs, `CausalSoDGraph` witness separation, `WitnessReview` gates, Public/Paillier Accords | None (optional read-only provenance tags only; never alters acceptance digests, quorum, or settlements) |
| `03 · Grammar` | **Fari / faric** | `fari/stream/v1` wire framing, closed vocabularies, compiled pure rules ([`routing/policy.fari`](../routing/policy.fari) -> [`routing/internal/rules/policy_gen.go`](../routing/internal/rules/policy_gen.go), [`lessons/policy.fari`](../lessons/policy.fari)) | Deterministic `Consult`, `SwitchSource`, `NextStage`, `Restart`, `ContinueTrial`, [`shared.fari`](../shared.fari), and [`votes.fari`](../handoff/votes.fari) math; zero mutable authority |
| `04 · Runtime` | **Nectere** | `GoalPlan` DAG, `PathIndex` leases, `dag-runner` recovery, `ExplicitModelPin`, quota gates, `comlinkbridge` peer auth & `PacketRouter` | Opt-in domain routing, shift switch guard (`SwitchSource`), curiosity probes (`routing.Reader`), mesh partner recall ([`neighborhood/partners`](../neighborhood/partners/README.md) / `Promote`), `refinementMemory`, duration `experience` |
| `Tier 0` | **Fides** | Portable standing verification of disclosed worker histories (handoffs, dissents, appeals, refuted claims) against independently retained task IDs, result hashes, and observer checkpoints | None (Memoria counts never substitute for, rewrite, or override Fides cryptographic standing) |
| `Tier 1` | **Speculum** | Reproducible build comparison, challenge-bound witness verification (`speculum/witness`), and `.speculum` capsules verifying source digests, build recipes, and independent operator signing keys | None (Memoria snapshots never attest to build reproducibility or bypass independent witness checks) |
| `Research` | **Memoria** | Own SHA-256 snapshot integrity ([`bank/reader.go`](../bank/reader.go), [`routing/tables.go`](../routing/tables.go)), canonical JSON decode ([`bank/packet.go`](../bank/packet.go)), [`TeacherVotes`](../routing/forecast.go) arithmetic, [`lessons.Check`](../lessons/README.md) digest verification | All downstream consumer choices; SHA-256 digests detect accidental or unpinned alteration, never authenticate publishers or establish real-world ground truth |
| `Research` | **Cogitamus** | Local `base/handoff.Seal`/`Open` single-frame signing (`nectere/fari.NewV1`), frozen-weight evaluators (`teaching`, `review`) | `TeacherVotes` vote-bank handoff (`T = 8`) and pinned `base/memoria` counts for frozen planners without mutating weights |

## 3. Versioned SHA-256 Count Snapshot Contract

### 3.1 Observed Count Snapshot Schema (`tell-abc-v1`)

Observed outcome rooms store immutable, canonical JSON snapshots at `<room>/<sha256>.json` (at most `4096` bytes) paired with a sorted writer registry at `<room>/<sha256>.ids`, owned by [`shared.fari`](../shared.fari), [`bank/reader.go`](../bank/reader.go), and [`bank/publish.go`](../bank/publish.go):

```json
{
  "schema": "tell-abc-v1-eaf8b3fb40684c9f6c4bd9aa15f3c431c1500c30dce6e5c6a5483dd3afb5388f",
  "group": "example",
  "previous": null,
  "writers": 1,
  "counts": [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 12],
  "registry": "<64-hex-sha256-of-canonical-sorted-ids>"
}
```

Field invariants enforced by [`bank.Open`](../bank/reader.go) and [`bank.Publish`](../bank/publish.go):

- **`schema`**: Must equal `bank.Schema` (`tell-abc-v1-eaf8b3fb40684c9f6c4bd9aa15f3c431c1500c30dce6e5c6a5483dd3afb5388f`), binding the snapshot to [`shared.fari`](../shared.fari). Changing event semantics still requires a new room.
- **`group`**: Room identifier matching `^[a-z0-9][a-z0-9_-]{0,62}$`, matching the requested `room`.
- **`previous`**: `null` for the initial snapshot, or the 64-lowercase-hex SHA-256 (`^[0-9a-f]{64}$`) of the exact parent snapshot.
- **`writers`**: Integer in `1..1_000_000`, equal to the length of the canonical sorted writer list in `<version>.ids`.
- **`counts`**: Exactly `27` integers indexed by `9*a + 3*b + outcome` for `a, b, outcome` in `0..2` (`A, B, C`). Every cell is in `0..12_000_000`, and `sum(counts) == 12 * writers`.
- **`registry`**: 64-lowercase-hex SHA-256 digest of the canonical JSON array of sorted unique writer IDs (`<version>.ids`, each matching `^[a-z0-9][a-z0-9_-]{0,62}$`).

### 3.2 Contribution Packets & Atomic Publication

- **Wire packet ([`bank/learn.go`](../bank/learn.go), [`bank/packet.go`](../bank/packet.go))**: Each learner emits a `Contribution` (`{schema, group, id, counts[27]}`) containing `12` discrete outcomes (`sum(counts) == 12`). Raw histories never leave the learner. `LearnJSON` and `Contribution.UnmarshalJSON` enforce strict single-pass field decoding (`object`) that rejects duplicate keys, extra fields, missing fields, null counters, and wrong lengths.
- **Atomic publish ([`bank/publish.go`](../bank/publish.go))**: `Publish` and `Collection.Publish` acquire the `<room>/.publishing` directory lock, confirm `current == expected` (failing with `"memoria: stale base"` on mismatch), check writer IDs against the full `<base>.ids` registry (failing with `"memoria: duplicate writer"` on reuse), and write `<version>.ids`, `<version>.json`, and only last `<room>/current` via `fsync` + atomic rename (`replace`). `Preview` computes the resulting SHA-256 digest without writing.
- **Independent pinning**: `bank.Open(root, room, version)` **never** reads mutable `<room>/current`. Callers must obtain and pass a trusted 64-hex version pin independently of the mutable pointer.

### 3.3 Pinned Routing Tables & Shared Experiment Catalog

- **Routing tables ([`routing/tables.go`](../routing/tables.go))**: `routing.LoadTables(root)` loads only four training files (`budget/results/model.json`, `intrinsic/results/longer.json`, `targeting/results/model.json`, `adaptive/results/model.json`) and verifies each against a compiled-in SHA-256 digest. No evaluation row, outcome, calendar, or hidden role is loaded.
- **Experiment catalog ([`lessons/README.md`](../lessons/README.md), [`lessons/policy.fari`](../lessons/policy.fari))**: `lessons.Check` verifies primary evidence digests and returns `Withhold` on missing/mismatched files, cross-room queries, or recorded holds. A successful benchmark never authorizes live production routing.

## 4. Abstention & Tamper Fail-Safe Rules

Tamper detection and abstention fail closed across every Memoria reader:

1. **Snapshot tamper checks ([`bank/reader.go`](../bank/reader.go))**: `bank.Open` bounds reads via `io.LimitReader(f, 4097)` (`<= 4096` bytes), verifies `sha256(raw) == version`, unmarshals, and verifies `bytes.Equal(json.Marshal(s), raw)` (rejecting duplicate keys, unknown fields, null counters, and noncanonical formatting) alongside `Schema`, `Group`, `Registry`, `Previous`, `Writers`, and `12 * Writers` total. Any failure returns a non-nil error.
2. **Table tamper checks ([`routing/tables.go`](../routing/tables.go))**: Any altered or missing training JSON fails `LoadTables` with `"routing: changed training table <name>"` or an fs error; `Tables.NewReader` rejects nil or unready tables (`"routing: missing training tables"`).
3. **Tied or empty forecasts ([`bank/reader.go`](../bank/reader.go), [`bank/precision.go`](../bank/precision.go))**: `Reader.Query(a, b)` computes unit-prior probabilities `(count[k] + 1) / (evidence + 3)` and sets `Forecast.Prediction = nil` on any tie (never defaulting to `"A"`). Unseen contexts and ties unresolvable within five decimals cause `Prompt(..., bank.Auto)` to return `nil, nil, nil`. Nil readers or out-of-range axes return an error (`unavailable`).
4. **Guarded domain & shift routing ([`routing/ledger.go`](../routing/ledger.go), [`routing/policy.fari`](../routing/policy.fari))**:
   - `Ledger.Choose` returns `Choice{Source: ""}` (abstain) when no candidate has evidence.
   - When an `incumbent` is supplied, `Choose` ignores pooled cross-topic history, requires complete local `width`-round windows (`1..32`) for both incumbent and challenger, and requires `lead >= margin` via Fari 4 `rules.SwitchSource` before displacing `incumbent`. Missing local incumbent history returns `"routing: incumbent requires local history"`.
   - `Promote` abstains (`""`) on an empty shortlist or empty first choice; invalid names, self-advice (`reader == peer`), or insufficient disagreement wins (`wins < 3` or `wins < 2*misses` via `rules.Consult`) retain `shortlist[0]`.
   - `Reliance` disables assistance (`0`) on incomplete or unequal calibration counts and breaks ties toward weaker reliance.
5. **Selective-feedback probe integrity ([`routing/reader.go`](../routing/reader.go), [`routing/priority.go`](../routing/priority.go))**: `Reader.Open` seals all eight topic choices before any grade arrives; a second `Open` before `Resolve` fails. `Reader.Resolve` verifies ownership and exact pending-round equality (`"routing: stale, altered or foreign round"`), leaving pending state and counters unchanged on error. Callers must **never** substitute `false` for an unavailable grade.
6. **Vote-bank posterior bounds ([`routing/forecast.go`](../routing/forecast.go))**: `TeacherVotes.Posterior(logits, temperature)` rejects `temperature <= 0`, infinite temperature, `sum(votes) > 1_000_000`, or NaN/Inf logits. A zero vote cell (`TeacherVotes{0, 0, 0}`) leaves the bare student distribution unchanged.
7. **Caller fail-safe rule**: Whenever any Memoria lookup returns a non-nil `error`, `Forecast.Prediction == nil`, or `Choice.Source == ""`, the caller records `unavailable` or `abstain`, preserves its authoritative baseline route, weights, leases, and policies unchanged, never falls back to `<room>/current`, and emits zero authoritative side effects.

## 5. Zero-Transcript & Forecast-vs-Observation Boundary

- **Zero-transcript isolation (Comlink)**: Relay-health routing consumes strictly bounded delivery/transport metadata (`delivery.Envelope.Outcome` in `{not_submitted, refused, switch_accepted, unknown, call_closed}`, relay/call identifiers, ack flags, and latency/error counters). Any payload carrying speech text (`Event.Text != ""`), `say` plaintext or ciphertext, `agree` bodies, prompts, or peer names is rejected before entering health telemetry.
- **Metadata-only runtime signals (Nectere)**: Domain routing ([`domains`](../domains/README.md)), shift detection ([`shift`](../shift/README.md)), curiosity probes ([`curiosity`](../curiosity/README.md)), mesh partner recall ([`recall`](../recall/README.md), [`neighborhood/partners`](../neighborhood/partners/README.md)), and `refinementMemory` accept only discrete `[0..2]` context buckets, binary hit outcomes, and bounded slot/peer identifiers—withholding raw transcripts, file paths, and evidence prose.
- **Forecast-vs-observation separation (Memoria & Cogitamus)**: Teacher predictions belong strictly in a separate vote bank ([`handoff/votes.fari`](../handoff/votes.fari), [`docs/handoff.md`](handoff.md), [`docs/precision.md`](precision.md)) evaluated via `routing.TeacherVotes.Posterior` and must **never** be fed into `bank.Learn` / `bank.Publish` observed count streams. Likewise, Cogitamus's pinned `base/memoria` snapshots (`cogitamus-v1`, `cogitamus-board-v1`) store discrete `[27]int` counts only, never prompts, transcripts, or held-out evaluation keys.

## 6. Pinning Architecture Under Partial Rollout & Failed Retry

Choosing how callers resolve snapshots determines whether the advisory invariant survives operational faults:

| Failure Mode | Design A: Mutable `current` Lookup / Fallback | Design B: Independently Pinned SHA-256 + Strict Abstention (**Recommended**) |
| :--- | :--- | :--- |
| **Partial rollout** (mixed reader/publisher versions or new room rollout) | Readers calling `bank.Current` or falling back to `<room>/current` silently drift onto mismatched snapshots, mixing populations or incompatible schemas across workers in the same round. | Old and new callers deterministically open their own pinned digests via `bank.Open(root, room, pin)`. Missing or mismatched snapshots abstain cleanly without altering baseline behavior. |
| **Failed retry** (publish conflict `"memoria: stale base"`, duplicate writer ID, or crash leaving `<room>/.publishing`) | Retrying readers that auto-follow `current` cannot distinguish stale state from a committed update; naive retry loops risk duplicating writers or reading partially coordinated state. | Existing pinned `<version>.json` snapshots are immutable and unaffected. Failed publishes abort before `current` moves; recovery is explicit—check for a live publisher, inspect `.publishing`, compute expected digest with `bank.Preview`, or continue abstaining on the last known-good pin. |

**Recommendation:** Mandate **Design B** for all runtime consumers. Never read `<room>/current` inside an advisory decision path; distribute the 64-hex version pin through the caller's own signed control plane (or explicit operator config) and fail closed to abstention whenever the pinned digest cannot be verified locally.

## 7. Caller Flows Using Existing Interfaces

### Normal Path

1. **Open pinned state:** Open an immutable room snapshot with `r, err := bank.Open(os.DirFS(dir), room, trustedPin)` (or load verified training tables with `tables, err := routing.LoadTables(os.DirFS(root))` and construct a per-room `reader, err := tables.NewReader(routing.Adaptive)`).
2. **Query advisory signal:** Request `f, err := r.Query(a, b)` (checking `f.Prediction != nil`), `ch, err := ledger.Choose(topic, candidates, 8, incumbent, 2)` (checking `ch.Source != ""`), `round, err := reader.Open()`, or `probs, err := votes.Posterior(logits, 8)` for a frozen teacher handoff.
3. **Apply within authoritative bounds:** Use the recommendation only to order candidates, guard a switch, or schedule a curiosity probe inside existing `TaskLease`, `ExplicitModelPin`, quota, and `admission.CallPolicy` constraints.
4. **Record independent observations:** Only after independent verification (never from a forecast), call `ledger.Observe(topic, expected, verifiedGrades)`, `reader.Resolve(round, verifiedHits)`, or `bank.Publish(dir, room, expectedPin, batches)`.

### Error & Abstention Path

1. **Detect tamper, staleness, or tie:**
   - Tampered bytes, excessive size, wrong room, or bad schema cause `bank.Open` to return `"memoria: snapshot digest mismatch or excessive size"` or `"memoria: unsupported snapshot or wrong room"`; altered routing tables cause `routing.LoadTables` to return `"routing: changed training table ..."`.
   - A tied context returns `err == nil` with `f.Prediction == nil`; a cold `Ledger.Choose` returns `Choice{Source: ""}, nil`; an unseeded incumbent returns `"routing: incumbent requires local history"`; a stale/foreign `Round` returns `"routing: stale, altered or foreign round"` without mutating counts.
2. **Fail safe:** On any error, `f.Prediction == nil`, or `ch.Source == ""`, the caller records `unavailable`/`abstain`, retains its baseline route/incumbent/weights unchanged, leaves rooms unmutated, and never falls back to `<room>/current`.

## 8. Companion Documentation

- **Memoria:** [README](../README.md) · [Reader and publisher guide](usage.md) · [Study retention and routing](retention.md) · [Numeric handoff](handoff.md) · [Precision study](precision.md) · [Shared experiment memory](../lessons/README.md)
- **Catena ecosystem companions:** [`nectere/docs/memoria-routing.md`](https://github.com/WillBeebe/nectere) · [`comlink/docs/MEMORIA_ROUTING.md`](https://github.com/WillBeebe/comlink) · [`cogitamus/docs/memoria-handoff.md`](https://github.com/WillBeebe/cogitamus) · [Catena Roadmap](https://github.com/WillBeebe/catena/blob/main/ROADMAP.md) · [Catena Collection](https://github.com/WillBeebe/catena/blob/main/collection.json)
