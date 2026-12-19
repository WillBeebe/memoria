# Learning who to ask

[Explore changing relationships](https://fari.fyi/memoria/partners.html) · [First protocol](protocol.md) · [Retry comparison](retries.md) · [Recursive neighborhoods](../README.md) · [Local exploration and Consilium](balance.md) · [When to consult](invitation.md)

Each of 128 groups can contact any of 120 groups outside its district. A group asks only when it has exactly one unresolved child. Its one-bit answer says whether the selected peer also saw exactly one. The group never sees which other peers would have helped. A positive reply can corroborate one local report in the existing hierarchy.

## What survived a restart?

Eight independent simulated networks trained for 10,000 windows each. A new process loaded the saved observations and picked a member of the correct hidden cohort on 1,013 of 1,024 first choices (98.9%). An empty reader got 41 (4.0%). Six of the 120 eligible peers were in that cohort. The hidden membership was used only for scoring.

In the first 250 practice windows, the restored reader detected 287 of 320 paired test incidents. The empty reader detected eight. Here a detection requires a root alert in the injected window and none in its untouched twin. The system can select a useful peer and still lack enough reports to reach the root.

| New root alerts per 3,200 probes | Original | One zone changes | Both change | Original returns |
|---|---:|---:|---:|---:|
| Fixed four-district spread | 100 | 56 | 84 | 97 |
| Frozen learned contacts | 2,798 | 1,458 | 44 | 2,794 |
| Empty start with retries | 2,173 | 2,345 | 1,931 | 2,498 |
| Restored without retries | 2,678 | 2,323 | 2,011 | 1,981 |
| Restored with periodic retries | 2,795 | 2,378 | 1,921 | 2,533 |

The original spread route addressed broader failures. These incidents are concentrated in eight related groups. The periodic reader reached 80% useful choices in the changed zone at the 1,050-window checkpoint. Its unaffected zone stayed at or above 502 of 512 useful choices. The frozen directory happened to fit again on return but could not follow changes. See [per-world outcomes and trajectories](results/score.json).

## When does remembering hurt?

On the first novel two-zone layout, periodic retries reached 80% alignment after 1,100 windows and the reader without retries took 900. On return the same readers took 300 and 1,000. We reserved a follow-up using the same eight starting rooms, two unfamiliar layouts and fresh streams. Each adaptive reader spent exactly 973,082 practice questions and 155,666 questions on injected probes. We measured the first checkpoint at or above 80% every 50 windows.

| Strategy | New D | Return 1 | New E | Return 2 | New alerts / 12,800 |
|---|---:|---:|---:|---:|---:|
| No retries | 1,000 | 900 | 1,000 | 900 | 7,809 |
| Every fourth search | 1,150 | 250 | 1,100 | 300 | 8,806 |
| One bounded pass | 1,000 | 350 | 900 | 350 | 8,913 |

Bounded retries found 107 more incidents than periodic retries, winning in six of eight worlds. Periodic retries were faster on both returns. All three had zero root wakes on 12,800 ordinary twins. This finite observation does not establish a zero false alarm rate. The synthetic cohorts, reliable replies and frequent training incidents favor discovery. Delayed or misleading peers, sparse incidents and different topologies remain untested. [Follow-up results](results/retry.json) include individual networks and checkpoint digests.

## Durable behavior

The [Fari rules](policy.fari) add two confidence points on a match and subtract one on a miss, within 0–8. A reader keeps asking its current contact while confidence is positive. At eight it remembers that contact in a four-entry list. At zero it explores a seeded permutation of legal peers. The periodic strategy retries on every fourth search. The bounded strategy tries the list once and favors discovery for 16 searches before retrying. Reaching eight refreshes the allowance. A recalled peer must earn new confidence.

The Memoria room `neighbor-relationships-v1` stores exact selected-edge counts, local confidence, the archive and search cursors. The [initial room](results/seed0.json) and [updated room](results/updated0.json) are the first world's snapshots after 10,000 and 20,000 practice windows. [Initial digests](results/history.json) and [final digests](results/retry.json) cover all eight. The follow-up resumed every bounded reader at window 15,000. Every subsequent route and the final saved bytes matched uninterrupted copies.

Run from the Memoria repository root using Go 1.26+.

```sh
make partners
```

This runs tests, vet and the race detector, then launches separate training and evaluation processes. All study outputs are compared byte for byte. The generated Go rules are checked in. With the Fari compiler available, `FARIC=/path/to/faric make partners-page` checks generation and renders `build/Partners.html`.

Use [New or Load](reader.go) with the calibrated model and an explicit strategy. Keep one ordered practice stream per reader. Only call `Practice` with complete, resolved training windows. A caller controls that provenance. For evaluation, copy `Routes()` into a separate neighborhood engine via `SetRoutes`. The study seals choices before looking up any replies. Probe scores, incident labels, phase boundaries and unselected alternatives never update the learner. Call `Save` to publish a digest-pinned snapshot. Resume with the same strategy to reproduce choices exactly. A different calibration is rejected. [Regression tests](reader_test.go) cover decision parity, isolation and restart.
