# Memoria Mater Watcher (`github.com/WillBeebe/memoria/mater`)

Read-only Design-B integration binding Memoria's immutable snapshot reader (`bank.Open` over `github.com/WillBeebe/memoria/pinned.Read`) to Mater's fenced `Projection` lifecycle (`projection.FencedView` and `projection.InvalidationHub`).

## Boundary and Guarantees

- **Zero pollution of root `memoria/go.mod`**: Lives in nested module `memoria/mater/` (`go 1.27.0`) requiring `github.com/WillBeebe/mater v0.5.0` and `github.com/WillBeebe/memoria v0.2.1-0.20261225181841-48678821fb09` with **zero `replace` directives** (`memoria/mater/go.mod`), keeping `make -C memoria verify` green and root `github.com/WillBeebe/memoria` strictly dependency-free.
- **Synchronous V01 invalidation & Fari policy gating**: `Registry` (`registry.go`) binds each view to room, normalized tenant (agreed across key, config, and authority), policy revision, authorization scope, claim revisions, and a tenant-scoped reverse claim-to-view map over `projection.InvalidationHub[ViewKey]`, attaching before approval and detaching cleanly on stop/close/replacement (`AttachedCount() == 0` after shutdown). Neutral V01 diff items (`invalidation.go`), relevant pin failures against a live approval, and material `SupportLedger` mutations mark affected views unavailable synchronously while preserving unrelated readers and distinct tenants, enforcing monotonic revocation/rollback rules (`internal/faripolicy/policy.fari`), `SupportLedger` rebuild equivalence (`support.go`), and unconditional snapshot-count equality whenever a `SupportLedger` is bound (nil ledger remains standalone).
- **Design-B pin-only reads**: `Watcher` (`NewWatcher(cfg)`) only opens explicitly approved 64-hex SHA-256 content pins via `bank.Open(cfg.Root, cfg.Room, pin)` at `SnapshotBound` (`4096` bytes). It never consults `<room>/current`, accepts at most `SnapshotBound` (`4096`) bytes (and may read one additional byte solely to reject oversize snapshots), and never silently falls back to an older pin when a requested pin fails verification.
- **Synchronous revocation and explicit abstention**:
  - `Approve(pin)` synchronously clears any previously cached `Forecast` before signaling the `Projection` loop; passing `""` revokes access immediately.
  - Missing, corrupt, oversized (`> 4096` bytes), wrong-room, or non-pin (`"current"`, `../`, short/uppercase) inputs publish `Forecast{Pin: pin, Reason: "unavailable", Prediction: ""}` (marshaled as `"prediction":null`), never retaining an earlier snapshot's prediction.
  - Valid snapshots distinguish unseen (`Reason: "unseen"`, `Evidence == 0`, `"prediction":null`), tied (`Reason: "tie"`, `Evidence > 0`, `"prediction":null`), and leader (`Reason: "leader"`, `"prediction":"A"|"B"|"C"`) states.
  - Zero model calls and zero network calls; the reducer executes deterministically inside `mater.Limits` (`DefaultLimits()` sets `MaxItems: 1, MaxBytes: SnapshotBound`).

## Lifecycle Paths & Contract Verification

1. **Normal path**: `w, err := NewWatcher(cfg)` -> `go w.Run(ctx)` -> `w.Approve(pin)` -> wait on `<-w.Published()` -> `f, ok := w.Current()` returns `ok == true` with `f.Reason` in `{"leader","tie","unseen"}` (recoverable across valid pin transitions).
2. **Error / invalidation path**: Calling `w.Approve("current")`, `w.Approve("../room/" + pin)`, or a tampered/oversized pin synchronously resets `w.Current()` to `(_, false)` before recompute, then publishes `Forecast{Reason: "unavailable", Prediction: ""}` (`"prediction":null`); calling `w.Approve("")` revokes access cleanly until a new pin is approved.
3. **Suite coverage**: `watcher_contract_test.go` verifies `Watcher` against Mater's `contracttest.Projections` (`P01`–`P04`, including `A -> B -> A` staleness fencing and `OnTransition` lifecycle events) and exhaustive bad-pin clearing (`TestWatcherContractBadPinClearingNoStaleFallbackAndReapproval`, `TestWatcherContractTieNullUnseenLeaderStability`, `TestWatcherContractLifecycleAndABAFencing`).

## Run & Test

```sh
GOWORK=off GOPROXY=off make -C memoria verify test-mater
go -C memoria/mater run ./cmd/memoria-watch -root ../bank/testdata -room test \
  -pin 7cd14ecc0c8ea67696f491fdfcd4a08654ec0b91e50cb087bff6e51477417dbf,798280f7923e1fa61cb5ec0323d2cb353987d81cbd773138079f26da4bc3b023
```

Supported CLI flags on `cmd/memoria-watch`: `-root`, `-tenant`, `-room`, `-x`, `-y`, `-pin`, `-reconcile`, and `-timeout`. Set `GOWORK` to a local Go workspace file when testing unreleased `mater` + `memoria` + `memoria/mater` changes together (note `make -C memoria test-mater` explicitly sets `GOWORK=off GOPROXY=off`).
