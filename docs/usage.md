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

## Operating limits

This is a trusted, local filesystem prototype. Protect the directory and contributor registry. SHA-256 detects accidental changes but does not authenticate writers. The directory lock can remain after a crash. Before recovery, check for a live publisher, back up the folder, verify the expected snapshot and inspect the registry. Use a pinned known-good digest for reads during recovery. The implementation offers no distributed locking, encrypted storage, automatic expiry or general cross-task mapping.
