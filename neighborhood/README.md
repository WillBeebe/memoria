# Recursive predictive neighborhoods

[Switch between four routes](https://fari.fyi/memoria/neighborhood.html) · [Initial protocol](protocol.md) · [Peer trial](peers.md) · [District diversity](spread.md)

A group can explain an unusual count by checking a neighbor’s schedule. It can also notice a gap in its own evidence. A single unexplained report may mean little locally. If one neighborhood slows in every group, discarding those reports hides a network-wide change.

## What the readers saw

We simulated 16,384 nodes in 1,024 neighborhoods, 128 groups, 16 districts and two zones. Each observer predicts a sibling’s aggregate behavior. The subject supplies the number of late nodes, or at higher levels the number of distinct children still reporting surprises. A zone report wakes the root. Each tick is a complete window. There is no penalty for service time in this experiment.

In the [first study](results/score.json) the hierarchy caught 3,200 of 3,200 zone slowdowns and only 118 of 3,200 evenly scattered events. It delivered zero ordinary root messages in 28,800 windows. A flat reader received 448,656 ordinary leaf reports and woke 223 times. It detected 113 scattered events. Withholding schedule information while keeping the same limits caused 1,047 ordinary root wakes. Local reasoning has a cost. The leaves still checked 29,491,200 ordinary readings. The higher levels checked 222,034 of 4,204,800 potential readings.

The selective reader asked 4,999,635 schedule questions across the 51,200 control and intervention windows. Asking all 59,904,000 questions led to the same forwarding decisions at every address. A question is useful only above the routine limit and inside the learned scheduled range. The simulation assumes a reliable, immediate answer.

## Where should an isolated observer ask?

The [second study](results/peers.json) let a group with one unresolved child ask a peer in a different district. Both peers need their own unresolved child in the current window. Each then sends only its own report. Across-zone pairing caught all two-zone scattered events but only 657 of 3,200 one-zone scattered events. Within-zone pairing caught 3,186 one-zone events and produced 17 ordinary root wakes. This motivated a third, separately reserved comparison.

| Root wakes in the [third study](results/spread.json) | Local only | Same other district | Other zone | Four districts |
|---|---:|---:|---:|---:|
| One per group in both zones | 135 | 3,200 | 3,200 | 3,200 |
| One per group in one zone | 55 | 3,188 | 643 | 3,198 |
| 128 random locations | 3,199 | 3,200 | 3,200 | 3,200 |
| 64 random locations | 1,927 | 3,193 | 3,190 | 3,192 |
| Whole zone during planned work | 3,170 | 3,170 | 3,170 | 3,170 |
| Ordinary windows out of 28,800 | 1 | 19 | 1 | 5 |

Each intervention row covers 3,200 paired windows. See `NewWakes` and `LostWakes` for differences from identical controls. Of 3,170 wakes during planned work with four-district routing, 3,168 were new. Thirty disruptions went undetected. A positive schedule check is a plausible explanation, never proof of cause.

In the four-district reader each group asks at most one peer. The eight sibling groups distribute those checks over four districts. The three pairing schemes made 148,685 peer queries each in ordinary windows. The two within-zone schemes shared two ordinary alarms, with 17 unique to the concentrated pairing and three unique to the spread pairing. These are small counts on one synthetic landscape. The numbers measure alerts and work, not battery life, latency or deployed mesh behavior. The topology is fixed by design. Only the forecast limits are learned.

## Reproduce and integrate

From the repository root use Go 1.26 or later.

```sh
make neighborhood
```

The target checks the [Fari policy](policy.fari) against an independent Go oracle, runs race tests and vet, then replays training and three studies in separate processes. It compares all outputs byte for byte. To rebuild the browser report, use `FARIC=/path/to/faric make neighborhood-page`. The checked-in generated rules allow offline Go use.

The [Memoria room](results/room.json) named `neighbor-lateness-v1` holds 1,497,600 resolved calibration counts, including zeros. Each of the 1,170 addresses has 1,024 routine and 256 scheduled samples. Lower forecasts are frozen before observing the next level. The evaluator sees only a [pinned snapshot](results/calibration.json). Forecasts, interventions and held-out scores stay outside training. The schedule flag and node lateness rates are simulated. See [the generator](study/world.go) for exact distributions.

Load a shared immutable model with `neighborhood.Load(path, digest)`. Use `neighborhood.NewWithPeers(model, neighborhood.Selective, neighborhood.Spread)` once per ordered stream. Supply `Step` with a positive increasing tick, exactly 1,024 counts in subject order, a schedule lookup and an optional trace callback. Reject incomplete windows before dispatch. A missing schedule cannot excuse an outlier. Use `Result.Root()` for an investigation request and `ByLevel` for costs. Peers use the original group counts from the same frame, with no second round of questions. The code simulates receipt delivery locally and performs no external action.

[Go API](engine.go) · [Policy and routing regression tests](engine_test.go) · [Original sleeping observers](../speculate/README.md)
