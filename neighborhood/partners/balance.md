# When should a neighborhood try an old contact?

[Interactive results](https://fari.fyi/memoria/balance.html) · [First protocol](balance-protocol.md) · [Follow-up protocol](challenge-protocol.md) · [Runtime exercise](https://github.com/WillBeebe/nectere/tree/main/experiments/consilium)

One eligible group can ask one of 120 distant peers whether it also has an unresolved report. Each group keeps four familiar contacts. With no confidence left it tries a pass through those contacts, then explores outside the archive. While confidence is positive it keeps asking its chosen contact. A contact must earn eight points to qualify as established. Only the selected peer supplies evidence. An agreement between experts earns no credit.

Each network started from its own [saved history](results/history.json). Over 10,000 additional practice windows one zone alternated between two arrangements and the other took fresh shuffles. They traded roles after 5,000. The side that started with repetition varied across the eight networks. No reader knew the calendar, cohort membership or switch. Every 25 windows we froze the plans and ran four pairs of held-out probes on separate engines. A detection is a root alert on the injected frame with no alert on its ordinary twin.

## The first rule stayed curious about stale relationships

A score of two initially allowed eight discoveries between archive passes. A familiar establishment raised the score by one and a novel one lowered it. Low scores meant 32 discoveries and high ones meant two. Scores moved in the expected direction for 641 of 1,024 groups. Without a successful establishment they could stay high indefinitely.

| First panel | New alerts / 12,800 | Ordinary alerts / 12,800 |
|---|---:|---:|
| No dedicated retries | 4,789 | 0 |
| Periodic | 5,692 | 0 |
| Bounded | 5,865 | 0 |
| Fixed 2 | 5,131 | 0 |
| Fixed 8 | 5,991 | 0 |
| Fixed 32 | 5,750 | 1 |
| Network mean | 5,731 | 0 |
| Local score | 5,766 | 0 |
| Local score with Consilium | 5,742 | 0 |

Consilium lets a discovery specialist challenge a memory specialist's plan to lead with the last established contact after losing confidence. If available, the preceding distinct contact moves to the front via rotation. In the first 250 windows of each interval, the pair detected 444 of 3,200 against 404 for the solo reader. That lead did not last. [Full first panel](results/balance.json) includes per-network results, score distributions and room digests.

## A failed pass is evidence

We kept those results and reserved new shuffles, practice streams and probes. The revised [Fari policy](policy.fari) deducts one point upon starting discovery after an unsuccessful nonempty pass, adds two on first establishing a familiar contact after search and subtracts one on establishing a novel one. Scores 0 through 4 mean 24, 16, 8, 6 and 4 discoveries respectively. This changes both the update rule and the spacing. Their separate effects remain unknown.

| Follow-up | Repeating / 6,309 | Shuffled / 6,491 | All / 12,800 | Ordinary alerts |
|---|---:|---:|---:|---:|
| Fixed 8 | 3,599 | 2,265 | 5,864 | 0 |
| Original solo | 3,491 | 2,111 | 5,602 | 0 |
| Original Consilium | 3,472 | 2,103 | 5,575 | 1 |
| Fixed 8 with Consilium | 3,654 | 2,185 | 5,839 | 0 |
| Responsive solo | 3,515 | 2,450 | 5,965 | 0 |
| Responsive Consilium | 3,474 | 2,417 | 5,891 | 0 |

Responsive solo beat fixed eight in six networks and the revised council in five. It gained 185 detections on fresh shuffles and lost 84 on repeats versus fixed eight. It trailed fixed eight by five early and 19 in the middle, then led by 125 late. All six methods used 972,915 practice questions, 155,700 injected questions and 66,452 ordinary questions. The [results](results/challenge.json) include every network. These eight simulations share initial rooms with the first panel. Zero ordinary wakes in one arm does not establish safety.

Of 512 groups moving from repeats to shuffles, 337 lowered their score, 142 tied and 33 raised it. In the reverse direction 308 raised it, 175 tied and 29 lowered it. Across all groups 645 moved as expected (63.0%), 317 tied and 62 moved the other way. In the last interval before and after the swap, observed retries went from 22.9% to 19.0% of searches for the first cohort and 17.5% to 29.2% for the second. These rates exclude retained contacts. The mix of groups still searching changes over time.

## Replay or use the policy

Run `make balance` with Go 1.26+ for historical and new replays, tests, race checks and vet. Use `make balance-page` with `FARIC` set to regenerate the report. To run the new policy use `partners.New` or `partners.Load` with `partners.Responsive`. Choose `partners.ResponsiveCouncil` to enable the experimental second opinion. The [Go implementation](balance.go) exposes `Preference` and a read-only `Propose` → `Counter` → `Agree` exchange. An offer applies only to an open search and its current window. Keep exclusive ownership of each reader. Only call `Practice` for complete training observations.

The existing room stores selected edge counts, the archive, search counters and the new local state. [A final room](results/challenge-responsive-final0.json) contains the first network's evidence. Keep its digest outside the room, and resume with the same strategy. Legacy strategies discard balance state. The original rooms remain reproducible. Resumed local learners matched uninterrupted routes for 5,000 further frames and ended with byte-identical snapshots. Held-out probes never entered the room. These are deterministic policy experts, with no model inference in the replay.
