# Local curiosity

**A change next door can be a useful warning.** When one former pair returned as three other links broke, the local reader reconnected in a median **26 rounds** versus 46 for the previous global reader. Remove those three breaks and the local median rose to **63 rounds**, versus 56 globally. An isolated return offered little reason to spend more evidence early.

The local reader requested **13.99 distinct peer tasks per round** across full, partial and no-return histories, 59.5% fewer than the global reader on the same seeds. It missed the 17-round goal and exceeded the stale-trust limit by one pair. No tested policy cleared all the [predefined requirements](protocol.md). This is an experimental reader. The previous reader remains available unchanged.

## What one alert does

[This Fari function](attention.fari) controls the voting and alert state of each relationship. The [graph runtime](graph.cjs) holds a flat edge list, a filter for each endpoint and each pair, and short-lived counters. An edge starts on the ordinary slow reader. After 128 consecutive linked decisions it earns a permanent archive entry. Until then it uses local grades without buying peer signs. After that it can ask for evidence even when it no longer has a vote.

1. Choose actions and buy prefixes of peer task IDs before seeing any current grades or signs. Shared task IDs line up across endpoints. Only one copy of each requested endpoint sign is needed. Even if one endpoint buys more, a pair only reads the prefix it requested.
2. Update a pair's likelihood from its selected grades and signs. Add evidence against the current decision to a running score with a floor at zero. For an inactive pair the increment is `180 × agreements − 94 × signs` plus the rounded quantity `2000 × (grade ratio − 1) / (grade ratio + 1)`. Reverse the sign for an active pair. The ratio compares shared and independent predictions. The main monitor also sums evidence from incident active links, excluding itself.
3. At 4,200 units of disagreement, try 32 signs instead of ten. Stronger evidence can raise this to 128. A link can invite links touching either of its endpoints. Receiving an invitation alone cannot send one onward. A voting change by an independently alert link can keep nearby requests elevated for six more rounds. A pair must earn its own vote. The likelihood threshold drops from 16,384 to 2,048 during a probe and to 256 when both endpoints show substantial doubt. A score below four ends the vote.
4. Optionally move the trigger by up to ±1,200 units with a seeded draw indexed by tick and edge. This is repeatable and independent of the simulator's random stream.

The [frozen settings](frozen.md) include a first-probe boundary correction made before inspecting evaluation scores. The initial pilot grid is archived for provenance. Five corrected development grids use 24 histories separate from the evaluation.

## Returning partners

We replayed **128 synthetic networks × 7 endings × 8 policies = 7,168 trajectories** of 10,000 decisions per domain. Each network has eight anonymous domains, 28 candidate pairs and matched potential observations. All readers start cold. The previous [global policy](../efficiency/README.md) goes from 32 to 96 everywhere at once. Its median for a single return with breaks was 47 on the previous panel and 46 here.

| Reader | Mean tasks | Peak | Full median | One + breaks | One alone | Strict full / 1,024 | Strict one + breaks / 128 | Stale partial / 384 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Local | 13.99 | 128 | 23 | 26 | 63 | 400 | 31 | 20 |
| With noise | 16.54 | 128 | 21 | 24.5 | 52 | 496 | 41 | 24 |
| Direct, short range | 11.47 | 32 | 83 | 90 | 80 | 8 | 3 | 9 |
| All neighbors | 15.45 | 128 | 17 | 40 | 86 | 664 | 22 | 21 |
| Fast | 22.77 | 128 | 18 | 18.5 | 36 | 627 | 71 | 14 |
| Fixed 16 | 16 | 16 | 102.5 | 101 | 99 | 2 | 0 | 0 |
| Global | 34.54 | 96 | 17 | 46 | 56 | 667 | 14 | 16 |
| Fixed 128 | 128 | 128 | 18 | 18 | 18 | 646 | 83 | 6 |

**Budget and accuracy.** Each task can supply one sign per requesting domain. The task count is the largest prefix anywhere in the network, even for one requesting pair. The local reader consumed 12.80 eight-sign equivalents per round, saving 63.0% of individual signs. Mean distinct tasks in the final 1,000 rounds were 14.84. During the 19 observations that informed decision 20, it spent 71.83 tasks on full returns, 42.50 on one return with breaks and 13.21 on one return alone. Prediction accuracy on full returns was 64.274% locally and 64.290% globally, a difference of 1,682 correct predictions over 10,240,000. Every reader also gets the eight local grades.

**Timing.** The population for median onset includes pairs stably absent in the same slow reference. The local reader missed 1/1,006 full, 0/126 single with breaks and 1/125 isolated opportunities. Failures count as 1,000 rounds. Onset dates the first decision in a run of 64 consecutive on decisions. Median confirmation came at 86, 89 and 126 respectively. For local minus global median onset, 4,000 paired network resamples gave descriptive 95% intervals of +5 to +7.5 rounds for full returns, −25 to −14 with breaks and +1 to +14 alone.

**Deadline and mistakes.** Strict success requires a link for the last 64 decisions before separation, absence for the last 64 before return and a link throughout decisions 20–83. It includes every possible return. In addition to the table, local succeeded on 258/640 partial and 2/128 isolated returns. The target was at least half for both full and single with breaks. The stale limit counts each separated pair used at least once in 1,000 rounds. Local used 7/1,024 in the no-return control, 20/384 (5.21%) on partial returns and 10/896 with a single return and other breaks. The 5% ceiling permitted 19/384. All-neighbor monitoring hit the cost and full speed targets but missed the other requirements. The fast variant stayed within all three stale limits at a higher cost.

**Two controls.** The ordinary middle grouping is ABE / CF / DGH. Reuniting CD alone among former pairs also breaks CF, DG and DH. The secondary panel starts its middle period with ABE / C / D / F / GH. There CD can reunite without any other change. We verified identical histories before the fork and identical underlying observations in seven of eight domains thereafter. In the separate 19-observation decoy, decisions through decision 20 match a full return. Local had 404 links on at decision 20. Sustained withdrawal began a median 29 decisions from the break. Of those 404 links, 29 were on at decision 100 after the break.

**Direct comparison after evaluation.** The frozen pair-only monitor had a short pressure range ending exactly at the 32-sign pilot boundary. It never bought 128. We kept that result and [replayed a direct monitor with the same pressure range as local](results/matched.json) on the same seeds. At 14.39 tasks its medians were 63 full, 63.5 with breaks and 63 alone. The local policy's benefit practically disappeared on an isolated signal. This comparison includes the neighborhood trigger, invitations and joint doubt rule together. It is exploratory.

## What happens at scale

A fixture starts one mature link just below its trigger on a binary tree with a ring joining the leaves. Each node has at most three neighbors. The next request touched **five links and six nodes** on [all three graph sizes](results/scale.json), up to 262,143 nodes and 393,214 edges. The six nodes each went from ten to 32 signs, adding 132 signs across 22 new indices. This measures one alert's immediate reach. Separate alarms can overlap. In the eight-domain trials, 8.65% of rounds saw any escalation, and all eight escalated in 3.16% of all rounds or 36.48% of rounds with escalation.

For the local policy the graph's typed arrays occupy `81 × nodes + 40 × edges + 1,388` bytes. The largest fixture used 36,963,531 bytes (35.25 MiB). This excludes the JavaScript engine, constructor inputs, temporary sets, caller-owned evidence, copies of tickets and snapshots. The reader traverses every node and stored edge each round. With a fixed evidence cap, time per round and graph storage are **O(nodes + edges)**. Linear growth in nodes requires a linear edge budget including any links between levels. A high-degree hub can still reach many nodes. The graph has no recursive copies of its neighborhoods.

### Background activity and serving

In an exploratory [no-change stress test](results/background.json), every edge starts archived and off. All domains are independent. Local preferences evolve independently and the peer signs are independent fair bits. We allowed 64 warmup rounds and measured the next 192 from seed 310000. These are short runs on a deliberately difficult background with many archived links. This test measures concurrent requests, separate from the eight-domain timing experiment.

| Nodes | Trigger | Nodes escalating per round | Rounds at 128 anywhere | Signs per node | Fixed batches | Grouped requests |
| ---: | --- | ---: | ---: | ---: | ---: | ---: |
| 1,023 | Local | 6.07% | 173 / 192 | 12.53 | 21.52 | 14.65 |
| 16,383 | Local | 5.64% | 192 / 192 | 12.42 | 21.00 | 14.65 |
| 262,143 | Local | 5.69% | 192 / 192 | 12.40 | 20.98 | 14.62 |
| 262,143 | With noise | 11.62% | 192 / 192 | 14.91 | 30.72 | 17.10 |

A fleet-wide barrier would still encounter a 128-task request every measured round in the largest graph. The [batch scheduler](serve.cjs) groups same-size requests within blocks of 256 consecutive node IDs, sending up to eight at a time. It retains the original endpoint IDs and task indices. Each scheduled request was checked against the original, including omissions and duplicates. A block is an example serving boundary. It need not coincide with a graph neighborhood.

The last two columns assume a batch costs its largest prefix. Sum those maxima, including every incomplete batch, and divide **both totals by the original count of eight-node batches**. Grouping reduced this work estimate by 30.3% while creating 4.0% more batches on the largest local run. This is a padding cost model. It assumes interchangeable batch slots and ignores scheduling, routing and network overhead. It leaves the 128 distinct global indices unchanged. With independent billing per sign, regrouping alone saves no observations.

## Replay and use

From the repository root with Node 22+ and standard-library Python, run the following commands. Only the HTML builder needs the Fari compiler.

```sh
node local/test.cjs
make local-development
make local
make local-direct
make local-background
node local/view.cjs
```

Open `build/Local.html` for the offline graph and comparisons. The [score file](results/score.json) contains the denominators, misses, costs and trace digest. The regular test exercises an entire network and checks the ticket API against the fast simulation through a restart. The complete replay compares all the frozen results. The additional direct and background tests are separate so the primary selection stays fixed.

Call `reader(n, edges)` from [reader.cjs](reader.cjs) with unique pairs `[i, j]` where `0 ≤ i < j < n`. Keep edge order stable. For reproducible noise, pass `{...policy, jitter:1200, seed:7}` as the third argument using the exported policy.

* Call `decide()` once. The ticket contains a choice per node, link votes, per-edge requested lengths, endpoint counts, word offsets and total word count. Snapshot and restore between decisions with `restore(reader.snapshot())`.
* Allocate `new Uint32Array(ticket.words)`. Optionally call `schedule(ticket.counts, (count, ids) => ...)` to fetch the prefixes. The callback must consume its borrowed ID array immediately or copy it before asynchronous work. Fetch the same task ID for matching bit positions across endpoints. Write bit `k` for endpoint `i` to bit `k % 32` at `ticket.offsets[i] + Math.floor(k/32)`. Leave unused high bits zero.
* Resolve the original ticket once with `resolve(ticket, selectedGrades, words)`. Supply a `Uint8Array` with one binary outcome per chosen action. Keep unselected grades and possible future observations outside the reader.

All marks, grades, signs and graphs here are synthetic. The study measures evidence, compute work under an explicit batching assumption and storage for the core arrays. It does not establish language model accuracy, real service throughput or a deployed fleet cost.
