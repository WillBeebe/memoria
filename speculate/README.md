# What wakes a neighborhood?

[Trace an event in the browser](https://fari.fyi/memoria/speculate.html) · [Search protocol](protocol.md) · [Short forecasts](followup.md) · [100 fresh runs](replication.md)

Each of 1,000 observers stores a forecast for a signal sent by its immediate neighbor. A cheap comparison can raise a graph event. A worker wakes, rechecks the evidence and decides whether to spend another graph walk. The only action in this experiment is to revise the ranked destinations. All observations, disruptions and service times are simulated.

## How much attention did it take?

We slowed ten signals at a time on a ring of 4,096 relays. Across 100 fresh runs every observer had one disruption and 99 ordinary trips. Both readers used a 99.9% prediction band. The short reader compared progress since the last receipt with a shared 25-step forecast. The long reader compared progress since its last full forecast.

| Across the 100 runs | Short | Long |
|---|---:|---:|
| Affected observers alerted within 200 steps, out of 1,000 | 999 | 898 |
| Alerted on the first possible receipt | 884 | 18 |
| Median delay, counting misses as 200 steps | 25 | 75 |
| Unaffected observers alerted in that window, out of 99,000 | 529 | 183 |
| Observer runs with no wake at any point, out of 100,000 | 97,010 | 98,262 |
| Receipt checks | 3,000,000 | 3,000,000 |
| Total wake events | 5,580 | 3,247 |
| Full revisions | 3,421 | 1,634 |
| Actual destination among 12 predictions, out of 100,000 | 27,928 | 28,018 |

With a 1% incident rate, 999 of 1,528 alerted observers in the detection window actually had a slowdown. The short reader detected problems earlier and spent more work on them. Final destination coverage was similar. These are repeated draws on one graph with one type of incident. [Inspect all 100 pairs](results/replication.json).

Each simulated worker takes one service tick. A queued observer counts as awake. The short reader spent 99.99442% of its simulated observer time asleep. This measure excludes the separate receipt checks, initial forecast and cache construction. It says nothing about CPU residency, energy, language model performance or wall time.

## What did Memoria store?

1. A training process wrote [171,520 resolved historical transitions](results/memory.json). The [Fari policy](policy.fari) rejects speculative branches and held-out outcomes. A relay can hold, advance or skip. Sparse addresses use the closest ancestor with 128 observations in a 12-level binary hierarchy, falling back to the root. Each of the three transitions gets one pseudocount.
2. A fresh process loaded the bank and launched 1,000 Go tasks. Each independently walked 1,000 steps for each search method. Paths that meet at a relay at the same time merge before pruning. The adaptive search removes at most 0.0000001 probability per step. Each tail of a prediction interval pays for the full missing mass. A separate process built a [shared lookup](results/near.json) of four byte-sized limits per relay, 16 KiB of row data before serialization.
3. Readers loaded the saved predictions and checked the bank identifier before scoring. A receipt reports the current position every 25 steps through step 750. The final 250 steps stay hidden. The evaluator alone knows that extra holds may occur from step 401 through 500.
4. A surprise raises an event in the [Pulse scheduler](../pulse/watch.go). A severe exception or two consecutive exceptions in the same direction trigger a new forecast from the observed position. An ordinary receipt needs no worker. Duplicate and stale events cannot provide additional votes. Missing receipts break the streak.

In the [original study](results/score.json), adaptive pruning reduced expanded edges from 3 billion to 308,870,400. That 89.704% reduction fell just short of the 90% goal. Peak frontier width fell from 2,001 to 198. The adaptive search retained 99.9938% of probability on average. Both searches placed the true destination in the first 12 for 271 of 1,000 undisturbed paths. Leaf-only history got 169, pooled history 103 and history shifted halfway around the ring 22. The simulated landscape has regional structure that favors sharing across nearby addresses.

When every signal slowed in the original test, a frozen forecast got 3 of 1,000 destinations in its top 12. The long 99% reader reached 365 with 1,732 revisions. Refreshing every 250 steps reached 536 with 3,000 revisions. A recent observation can improve the destination estimate even when the signal stays inside the band. The [follow-up](results/follow.json) and replication used new trajectories.

## Run or reuse it

From the repository root, Go 1.26+ and the checked-in Fari output are sufficient for the offline replay.

```sh
make speculate
```

This runs tests, the race detector and vet. It then runs `train`, `forecast`, `near`, `score`, `follow` and `replicate` in separate processes and compares the saved evidence and results byte for byte. Generated forecasts stay in `build/speculate/`. With the [Fari compiler](https://github.com/WillBeebe/fari) available, run `FARIC=/path/to/faric make speculate-page` to check generated policy code and build `build/Speculate.html`.

For an event loop, load the bank with `LoadBank`, use `bank.Graph(Shared)` and call `g.Predict(origin, 0, Adaptive)`. Load the short table once with `LoadNear` using the same bank identifier. Share the graph and table across observers. Each local loop owns one monitor from `InstallNear(walk.Plan, near)`. On a new receipt, `Check` returns an event and a wake flag. Use `pulse.NewWatchers` with `Wake`, `Take` and `Park` to schedule work. When a ticket is served, `Resolve` rechecks the event and reports separately whether it revised the forecast and whether the recommendations changed. See [the evaluator](study/score.go) for the complete loop.
