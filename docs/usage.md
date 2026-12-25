# Reader and publisher guide

Start with the [local walkthrough](../README.md#try-it-in-a-minute). Run `make native` once from the Memoria checkout with Go 1.26 or newer. Use `build/memoria` for the examples below. Only the local publisher needs write access to the shared directory.

## 1. Give each population a room

Select a room for a task, event definition and population. Separate different rules, opponents or environments, even if they all use the letters A, B and C. A room name or contributor ID is 1–63 lowercase letters, digits, underscores or hyphens and starts with a letter or digit.

Feed one JSON object on standard input to `build/memoria learn DIR ROOM`. Its `id` identifies this contribution and its `events` must contain exactly twelve pairs like `["CABB","C"]`. The history has 2–6 symbols from ABC and the result is one observed symbol. A worker outputs one line of JSON. Keep the raw events on the originating machine. Share only the contribution.

The [Fari program](../shared.fari) maps the last two symbols to 0–8 and stores three counters for each. A contribution carries its ID, room, schema and counters. A schema digest covers the Fari program. Changing the event meaning still requires a fresh room.

## 2. Publish and pin

Pass one or more contributions, one per line, on standard input. Use one trusted publisher per room. To extend the example in the README, keep the first snapshot pinned while adding a second contributor.

```sh
v1=$(cat "$pool/example/current")
awk 'BEGIN {printf "{\"id\":\"bob\",\"events\":["; for(i=0;i<12;i++) printf "%s[\"BB\",\"A\"]", i?",":""; print "]}"}' |
  build/memoria learn "$pool" example |
  build/memoria publish "$pool" example "$v1"
build/memoria predict "$pool" example CABB "$v1" --decimals 2
build/memoria predict "$pool" example CABB --decimals auto
```

Use `initial` for the first publish only. Each update checks the previous digest and rejects reused contributor IDs, invalid totals and stale versions. The bank holds at most a million contributions. The manifest points at the newest snapshot. The first read above still predicts C. The latest version has a tie and returns a null prediction.

## 3. Choose a reader

```text
build/memoria predict DIR ROOM HISTORY [SHA256] [--decimals auto|0..5]
```

- `counts` are exact outcomes for this context. `evidence` is their sum. `writers` counts contributors to the entire room.
- `probabilities` apply a symmetric prior of one per symbol, so P(k) = (count(k) + 1) / (evidence + 3).
- `prediction` is the unique favorite or null. A tie is not evidence for A. With no observations the three smoothed probabilities are equal and the prompt is null.
- `prompt` shows unsmoothed percentages, rounded half up independently. They may sum to 99% or 101%. Fixed precision defaults to zero. It can hide small differences. `auto` requests the shortest representation that preserves the leader and suppresses the prompt if none through five places does. `decimals` reports the chosen width when a prompt is available.

An agent can use the numeric prediction directly. If language interpretation is useful, send only the prompt. The precision setting leaves the snapshot unchanged. Additional digits cannot create additional observations.

## 4. Coordinate workers

In a Nectere graph, fan out independent learners, collect their JSON lines at one publisher and pass its version to all readers. Preserve the chosen room, version and evidence size with each decision. Record the next observed outcome separately. Compare recent results with a no-memory baseline before reusing the snapshot in a changed environment.

The [teacher study](precision.md) stores model guesses in a separate vote file. The live publisher accepts a trusted source of observed outcomes. It cannot establish whether an outcome actually occurred. Never recycle forecasts as observations.

## 5. Pinned byte reader (`github.com/WillBeebe/memoria/pinned`)

Under Memoria's Design-B pin-only invariant ([advisory boundary](advisory-boundary.md#6-pinning-architecture-under-partial-rollout--failed-retry)), runtime readers must never consult mutable `<room>/current` pointers or silently fall back to an older snapshot on failure. Package `pinned` provides the shared bounded SHA-256 snapshot reader used by `bank.Open` and downstream snapshot callers:

- **Entrypoint & options:** `pinned.Read(root fs.FS, room, version string, opts pinned.Options) ([]byte, error)` with `Options{MaxBytes int64, RoomCheck func(string) bool}` (`DefaultMaxBytes = 4096`).
- **Two-layer room validation:** A non-overridable path-safety floor rejects empty rooms, lengths `> 64`, non-alphanumeric leading bytes, characters outside `[A-Za-z0-9._:-]`, `".."`, and invalid `fs.ValidPath("<room>/<version>.json")` paths before invoking `opts.RoomCheck` (which defaults to `pinned.DefaultRoomCheck`: `^[a-z0-9][a-z0-9_-]{0,62}$`, max `63` bytes).
- **Strict 64-hex pin & overflow-free read:** `pinned.IsValidPin` requires exact 64 lowercase hex characters (`"current"` and uppercase hex fail at `StageValidate`). `Read` reads via `io.LimitReader(er, opts.MaxBytes)` without computing `MaxBytes + 1` (safe up to `math.MaxInt64`), performs a single 1-byte oversize probe guarded by `len(raw) == opts.MaxBytes && !sawEOF` (zero post-EOF reads), and checks `sha256(raw) == version`.
- **Stage-preserving fail-closed errors:** Every failure returns `*pinned.Error{Stage, Sentinel, Room, Pin, Path, Limit, Err}` implementing `Error() string` (without echoing unvalidated `Room`/`Pin`) and `Unwrap() []error`:
  - `StageValidate`: `ErrNilFS`, `ErrInvalidLimit` (`MaxBytes <= 0`), `ErrInvalidRoom`, `ErrInvalidPin`.
  - `StageOpen`: `ErrNotFound`, `ErrIO` (including nil `fs.File`).
  - `StageRead`: `ErrIO`, `ErrTooLarge` (snapshot exceeds `opts.MaxBytes`).
  - `StageDigest`: `ErrDigestMismatch`.
- **Caller-owned decoding:** `pinned.Read` returns verified raw bytes only; JSON canonical round-trip, schema checks, writer registries (`bank`), and epoch freshness stay in the caller.

### Normal vs. Exception Path (Synthetic Go Example)

```go
// Normal path: immutable snapshot verified against explicit 64-hex pin.
payload := []byte(`{"schema":"example/v1","ok":true}`)
pin := contracttest.PinBytes(payload)
root := fstest.MapFS{"room-alpha/" + pin + ".json": {Data: payload}}

raw, err := pinned.Read(root, "room-alpha", pin, pinned.Options{MaxBytes: pinned.DefaultMaxBytes})
if err != nil || !bytes.Equal(raw, payload) {
    t.Fatalf("unexpected read failure: err=%v len=%d", err, len(raw))
}

// Exception path: mutable pointer, tampered bytes, or oversize payload fail closed.
// Expect errors.Is(err, pinned.ErrInvalidPin) at Stage == pinned.StageValidate with zero FS access.
if _, err := pinned.Read(root, "room-alpha", "current", pinned.Options{MaxBytes: pinned.DefaultMaxBytes}); !errors.Is(err, pinned.ErrInvalidPin) {
    t.Fatalf("expected pinned.ErrInvalidPin, got %v", err)
}
```

At the higher `bank` layer, `bank.Open(root, room, pin)` delegates byte reading to `pinned.Read` at `DefaultMaxBytes`, maps `ErrNilFS`/`ErrInvalidRoom`/`ErrInvalidPin` and `ErrTooLarge`/`ErrDigestMismatch` to structured errors, and separately verifies canonical JSON and `12 * Writers` totals. Note the three distinct outcomes: a missing/tampered/oversized snapshot returns a non-nil `error` (fail closed to `unavailable`/`abstain`), a valid tied `Reader.Query(a, b)` returns `err == nil` with `Prediction == nil`, and valid older pinned snapshots remain readable whenever a caller intentionally selects an older pin under partial rollout.

## 6. Reusable Pinned Contract Suite (`github.com/WillBeebe/memoria/contracttest`)

Callers wrapping or extending `pinned.Read` or custom `RoomCheck` callbacks can import `github.com/WillBeebe/memoria/contracttest`:

- `contracttest.PinBytes(raw []byte) string`: computes the canonical lowercase 64-hex SHA-256 pin for synthetic fixtures.
- `contracttest.RunReadContract(t, readFn)`: verifies 4 KiB / 4 MiB / `MaxBytes=1` / exact-limit reads, `math.MaxInt64`/`math.MaxInt` overflow safety, zero post-EOF probe reads, strict stage validation order, open/nil-file/read/probe error propagation, `ErrDigestMismatch`, the Design-B `<room>/current` trap, `*pinned.Error` formatting & `Unwrap()`, real `os.DirFS`, and concurrent `-race` safety (exercised by both `pinned_test.go` and `bank/pinned_test.go`).
- `contracttest.RunNectereRoomPolicy(t, roomCheck)`: tests synthetic allowed labels (including 64-byte non-hex rooms) against path traversal, whitespace, `swm-`/`conv:` prefixes, transcript-leakage keys, UUIDs, `>= 16`-char hex runs, and `>= 7`-digit runs (`TestContractSuiteSelfCheck`).

## 7. Design-B Invariants & Operating Limits

This is a trusted, local filesystem prototype. Protect the directory and contributor registry. SHA-256 detects accidental or unpinned alteration but does not authenticate writers or grant runtime authority. Under Design B:

- Never read `<room>/current` inside an advisory decision path or watcher loop; distribute explicit 64-hex version pins through the caller's own control plane or configuration.
- Keep `error != nil` (`unavailable`/tampered), `Prediction == nil` (`unseen`/tied, `err == nil`), and caller-enforced freshness checks strictly separate.
- The directory lock (`.publishing`) can remain after a crash. Before recovery, check for a live publisher, back up the folder, verify the expected snapshot, and inspect the registry using a pinned known-good digest. The implementation offers no distributed locking, encrypted storage, automatic expiry, or general cross-task mapping.
