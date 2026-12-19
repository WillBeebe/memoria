# Asynchronous curiosity

[Try the interactive comparison](https://fari.fyi/memoria/pulse.html) or run `make pulse` from the repository root with Go 1.26 or later. The scheduler, synthetic data generator, replay, scorer and tests use the Go standard library and compiled Fari. No model or network connection is required.

**A quiet neighborhood can leave its timer alone while a different one asks for more evidence.** On identical simulated service traces, independent clocks finished the fixed workload in **76.15% less time**. With adaptive sleep the live reader recovered an isolated relationship in a median 88.5 ticks, compared with 208 for the barrier and 44 for continuous independent service.

## Two different tests

The [protocol](protocol.md) reserves 128 new networks of 64 neighborhoods and 10,000 ticks each. Each neighborhood watches one previously archived pair on a ring. Three times, a group of eight adjacent pairs and one distant pair return and separate. The scheduler receives no calendar or group labels. This isolates scheduling from the earlier [domain-link reader](../local/README.md). The units are different. This test counts a peer agreement for a single pair as one task. It does not reuse that sign across other pairs.

**Fixed work.** Replay the first 512 jobs at each independent worker, preserving widths, service times and missing replies. For a barrier, sum the slowest duration in each wave. For independent service, take the longest total across workers. We measured 4,194,304 jobs, 59,411,478 tasks and 4,153 timeouts. Mean completion fell from 2,536.58 to 604.92 ticks per network. The paired 95% bootstrap interval for the reduction was 76.04% to 76.26%, above the 10% target. Uniform one-tick service took exactly 512 ticks both ways. The live uniform controls also gave identical votes at every tick and identical scheduler counters.

**Live decisions.** Each policy can decide when and how much to buy. Faster service may buy more evidence within the same time horizon. Work counts all requests including timeouts and outstanding jobs. The barrier publishes a wave's results once everyone has replied or expired. The other policies publish each reply independently.

| Policy | Tasks per neighborhood per tick | Sleep | Blocked | Group return | Isolated return | Isolated p95 | Withdrawal | False pairs / 7,040 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Wait for all | 3.01 | 0% | 77.93% | 194.5 | 208 | 539 | 195 | 16 |
| Independent, always active | 13.15 | 0% | 0% | 44 | 44 | 108 | 44 | 98 |
| Fixed rest, alone | 3.57 | 73.3% | 0% | 160 | 170.5 | 414 | 158 | 23 |
| Adaptive rest, alone | 4.01 | 69.9% | 0% | 86 | 90.5 | 302 | 86 | 29 |
| **Adaptive rest with invitations** | **4.09** | **69.75%** | **0%** | **79** | **88.5** | **300** | **83** | **27** |
| Same, 16 slots | 3.40 | 57.61% | 17.39% | 127 | 142.5 | 391 | 124 | 16 |

Time columns show median ticks except the 95th percentile. Recovery and withdrawal require the correct vote in the preceding 64 ticks and then 64 consecutive correct ticks completed within 1,000. Date that run at its first tick. Count failures at 1,000. There were 3,072 grouped returns, 384 isolated returns and 3,456 withdrawals per policy. The adaptive reader with invitations had zero misses, but only **5 of 384 isolated returns** met the earlier 17-tick ambition. The difference in median isolated onset from the barrier was −119.5 ticks, with a paired 95% interval of −138 to −105. Both intervals use 4,000 network resamples.

The main adaptive policy passed all three sleeping targets. It spent less than 16 tasks per neighborhood per tick, beat the barrier on isolated median recovery, and held a wrong vote for only 0.00629% of unchanged pair time. The last column counts unchanged pairs ever trusted, even briefly. Sleeping saves samples and slows down recovery compared with remaining active. Invitations helped more in the group. The small difference for an isolated return alone is weak evidence for a benefit.

**Service assumptions.** A job takes one tick with probability 97%, two with 2% and eight with 0.9%. A missing reply expires at tick 12 with probability 0.1%. Durations are indexed by network, node and ordinal request, independent of width. Evidence refers to dispatch time and is keyed by network, node and tick. Independent binomial increments couple the 10, 32 and 128 task prefixes. A true pair agrees with probability 0.545, a separated pair with 0.5. The simulation excludes model inference, routing overhead and the runtime price of a wider batch. It cannot predict production throughput.

## Using the shared library

Import `github.com/WillBeebe/memoria/pulse`. The [scheduler](scheduler.go) owns timers and outstanding tickets. [Fari](policy.fari) chooses request widths, rest duration, escalation and vote changes. [Receipt rules](receipts.fari) decide whether to apply a reply and how to handle a wake-up. The same rules are available as Go packages `pulse/rules` and `pulse/receipts` and a [portable Fari table](receipts/table.json) for the finite decisions. Tests compare every table row to the generated Go and check source digests.

```go
s, err := pulse.New(pulse.Config{
    Nodes: 3, Slots: 2, Timeout: 12, Mode: pulse.Adaptive, Invite: true,
}, []pulse.Edge{{A: 0, B: 1}, {A: 1, B: 2}})
if err != nil { return err }
job, next, ok, err := s.Take(0)
if err != nil { return err }
if !ok { return waitUntil(next) }
// Request job.Tasks aligned pair observations. Keep the original ticket.
linked, err := s.Reply(1, job, agreements)
```

Drain due jobs up to capacity. React to incoming replies and external `Wake` calls before the next timer expires. Use one monotonic clock. A duplicate, altered, expired or foreign ticket cannot update a vote. Invalid counts leave the current ticket usable until expiry. A wake during a request sets one pending hint. A repeated wake of a ready node leaves its queue position unchanged. A neighbor can request scrutiny but cannot donate a vote. An invited observation cannot send a second-hop invitation.

For real time, [Run](live.go) drives this queue with one timer. The caller owns the transport. Dispatch and observation callbacks must return promptly. Cancel remote work at the supplied deadline or on context cancellation. The local expiry releases the slot and rejects late replies. It cannot cancel an uncooperative service. The live test withholds one response while another neighborhood completes four requests. The Go race test also exercises concurrent replies.

**Scaling.** A binary tree with a ring through its leaves starts fully asleep until tick 100. We wake node 1 early. Three unanimous batches alert its three neighbors. By tick 7 the active set is exactly 0, 1, 3 and 4 at all three sizes up to 262,143 nodes. On the largest graph, 262,139 monitors stayed asleep and the scheduler recorded 1,834,994 sleeping monitor-ticks. This checks a single alarm, separately from the 64-node trials.

Storage is O(nodes + edges), with one entry per monitor in either the ready heap or the expiry heap. Each dispatch, completion or expiry costs O(log nodes). A notification visits incident edges and may adjust one heap position per neighbor. A hub can still be expensive. Only construction and explicit diagnostic snapshots need a full pass. The study keeps its own scoring history outside the scheduler.

## Reproduce

```sh
make pulse-test     # Go tests, vet and race checks
make pulse          # paired replay and byte comparison to results/score.json
make pulse-rules    # compare generated Go and JSON with FARIC set
make pulse-page     # compile Fari CSS and generate build/Pulse.html
```

For generation use Fari commit `584b2b5` or a compatible compiler. With `faric` on PATH, `go generate ./pulse` regenerates both library targets. [Raw counters and the replay digest](results/score.json) are committed. Per-network rows stay in `build/pulse.json`. Keep these synthetic results separate from observed agent outcomes and training.
