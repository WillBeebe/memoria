# Can a fresh 8B find its own evidence?

A frozen Qwen3 8B could follow three records through a 4,096-card Memoria library. **Finding the right records was much harder than reasoning across them.** On the final 128 searches, changing only the wording of the clues moved exact retrieval from 34 to 61 successes. On those 61 successes the reader also got every state right on 179 of 183 attempts. Across all searches that is **179/384 (46.6%)** end to end.

[Protocol and amendments](../retrieve/protocol.md) · [Fari controller](../retrieve/search.fari) · [Final scores](../retrieve/results/field-score.json) · [Reproduction](../retrieve/README.md)

## What the model controlled

The [previous experiment](composition.md) supplied all the right maps. Here a wrong query can send the reader into a different part of the library.

We took 4,096 individual saved [Qwen3 14B forecasts](../handoff/results/validation/teacher.jsonl). Each forecast supplied the payload of one card. Its A/B/C choice rotates three states by 0, 1 or 2 places. We generated the index, clues, directed links and tasks. This tests retrieval of stored predictions. The 14B did not author the graph, and we did not train either model during this experiment.

Each of 16 animals, 16 fruits and 16 instruments gives one field of a unique key. All 4,096 combinations exist. For example, a search may describe a slow garden gastropod, an orchard fruit with a narrow top, and a squeezebox. The reader must resolve those clues to **snail · pear · accordion**. A different valid noun opens a real but potentially irrelevant card.

The model selects the query terms. Fari assembles the address. At each of the first two cards the reader chooses between a sender and a recipient based on the requested direction. Only the chosen reference supplies the next clues. After three reads the model sees the maps on those cards and chooses one symbol per step as in the prior arrow experiment. No program corrects the route. A separate local scorer follows the intended links.

This is a structured search task. The host supplies the field boundaries, exact-match index, three-read budget, two possible directions and three permitted states per step. It also reuses model outputs on identical prompts. The 8B never needs to fit 4,096 records in its context. It has no retry or mechanism to decide when to stop.

## What worked

Each panel has 64 starting keys and two opposing goals per key. An exact search must find **all three addresses in order**. For each search we try all three state starts. Joint success requires every address and every generated state to be right. An invalid query is a miss. Rows with the same panel use the same cases.

| Panel and query method | Exact searches / 128 | Joint successes / 384 |
|---|---:|---:|
| A · choose menu letters from descriptions | 0 | 0 |
| A · choose letters with exact names supplied | 0 | 0 |
| A · reverse menus and link positions | 0 | 0 |
| A · write all three names from descriptions | 12 | 35 |
| A · copy exact names | 128 | 369 |
| B · write all three names from descriptions | 8 | 24 |
| B · copy exact names | 128 | 366 |
| C · write all three names from descriptions | 12 | 35 |
| C · same prompt with the full vocabulary | 12 | 35 |
| C · resolve one field at a time | 24 | 70 |
| D · resolve one field at a time | 34 | 101 |
| D · same method with reworded clues | **61** | **179** |
| D · supply the correct records directly | 128 by construction | 372 |

Only the menu test was planned at the outset. Each follow-up was chosen after inspecting earlier results. Panels B, C and D use new roots and intended cards disjoint from earlier panels. All use the same frozen library. D also includes 48 new descriptions fixed before testing. These are descriptive comparisons.

**A valid query can be wrong.** On C, showing all 48 allowed names increased completed searches from 22 to 125. Both versions found exactly 12 correct paths. Only three successes coincided. On A the reader correctly followed the maps it actually opened on 369/384 attempts, even though no search found the intended path. It still guessed 121 final states correctly. [Menu scores](../retrieve/results/score.json) · [Free queries](../retrieve/results/query-score.json) · [Vocabulary comparison](../retrieve/results/guide-score.json)

**Individual errors compound.** Each route uses nine terms. On D the reader correctly resolved 41/48 original descriptions and 44/48 reworded descriptions. In the latter run it called a banana a pineapple, a strawberry a cherry, a trombone a trumpet and a tuba a trombone. Replaying all 96 answers one sequence at a time gave byte-identical logs to batches of eight. The 128 reworded searches narrowed to 106 correct first records, 79 correct first two records and 61 correct complete paths. Only 19 paths were correct under both phrasings.

**Why the score depends on what we count.** On D with reworded clues, 251/384 endpoints were correct. Of those, 72 came from the wrong records. The remaining 179 had every address and state correct. Both directions succeeded on 17/64 starting keys. An exact script with the correct dictionary could solve every route. A constant final answer gets 128/384 because each map is a permutation. Independent uniform guesses in the menu test have probability 1/4,096 of opening the right first record and 1/(4 × 4,096³) of finding the complete path.

The 384 starts share 128 searches, and each pair shares a root. The single-field reader uses only 48 distinct questions per wording and four distinct binary prompts. Giving it these boundaries is substantial assistance. The run demonstrates sensitivity to wording and a way to localize errors. It does not measure unrestricted search, real-world forecasting or generalization to a new domain.
