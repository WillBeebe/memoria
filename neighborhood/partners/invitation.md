# When should Consilium ask for help?

[Interactive report](https://fari.fyi/memoria/invite.html) · [Prior experiment](balance.md) · [Nectere demonstration](https://github.com/WillBeebe/nectere/tree/71b66b7da3b6fa1c007e66592b1c8eac5b85da95/experiments/consilium)

**Learned invitations cut the number of conversations. They did not consistently beat both endpoints.** If the goal is to preserve the always-consult strategy's questions, reuse its ordering for the rest of the search pass. The simulation checked the resulting route after every practice window.

## What the reader knows

An eligible group has one question. Confidence, the four-contact archive and exploration intervals follow the previous responsive policy. The memory specialist starts with the newest entry. The other specialist can move a distinct former contact to the front if the usual lead just lost credit. The invitation decision is made on the first slot of a pass when this change is possible. A retained contact, discovery or continuation does not need a fresh consultation. The reader keeps the chosen order even through temporary positive credit. It can choose again for the next pass.

The [Go reader](invitation.go) and [Fari rules](policy.fari) learn separately for each of 128 groups and two contexts, a local return score below two or at least two. Within each context the two options start with two points each. Only the selected option gets a grade. A success adds two points, a miss removes one, bounded at zero and eight. Ties favor asking in the high-return context. Try the other arm on the second opportunity. Invert the preference every eighth opportunity to continue exploring.

The first learner grades the first reply. The follow-up waits until that candidate reaches eight confidence or loses credit. A single match earns no immediate grade for the second learner. Neither sees a hidden cohort, calendar, root score, rejected peer's answer or probe outcome. The arm scores estimate local usefulness. A local success may still fail to generate an alert at the root.

## Two reserved comparisons

Each panel starts with the same eight trained rooms and new streams, 10,000 practice windows per network. One zone alternates between two layouts while the other changes every 1,000 windows. For interruptions, a shuffle lasts 150 windows before the original arrangement returns for 850. The zones switch roles halfway. We freeze plans every 25 windows to score four pairs of fresh injected and ordinary observations. A new detection needs an alert at the root on the injected twin alone.

The [initial protocol](invitation-protocol.md) required more detections than both solo and always on each panel, no more ordinary alerts and fewer consultations than caching. First-reply learning scored 5,685 against 5,659 solo and 5,763 always on sustained changes. It scored 7,441 against 7,455 and 7,403 on interruptions. The alternating control led with 5,765 and 7,474. All arms had zero ordinary alerts on sustained changes and two on interruptions. See [first results](results/invite.json).

We froze a [second protocol](confirmation-protocol.md) and used entirely new streams to test delayed credit. Each detection column below covers 12,800 pairs. Consultations count logical invitations on eligible practice searches over 80,000 windows per policy in each panel. A route preview is free. These are direct policy simulations. Physical message delivery is tested separately.

| Policy | Sustained detections | Consults | Interrupted detections | Consults |
|---|---:|---:|---:|---:|
| Solo | 5,953 | 0 | 7,443 | 0 |
| Always | 6,072 | 273,419 | 7,408 | 188,020 |
| Cached order | 6,072 | 10,254 | 7,408 | 6,679 |
| Alternate | 5,976 | 5,394 | 7,406 | 3,752 |
| Return score | 5,931 | 1,263 | 7,411 | 2,525 |
| First reply | 5,981 | 4,321 | 7,435 | 3,788 |
| Full confidence | 5,988 | 3,900 | 7,443 | 3,543 |

Every method had one ordinary alert on sustained changes. On interruptions the two learners had one each and the others had none. The new learner lost to always in seven of eight networks on sustained changes. On interruptions it tied solo overall, with 669 detections exclusive to each. It gained seven and eight detections over the first learner. Small differences in eight synthetic networks with shared starting rooms are weak evidence. [Follow-up results](results/confirmation.json) include counts per network, paired disagreements, practice questions, costs by cohort and half, and restart digests.

Over the two follow-up panels, skipping redundant exchanges took calls from 461,439 to 16,933 (96.33% fewer) with identical routes. The delayed reader spent 7,443 calls across 17,321 eligible opportunities on its own paths. That is 9,490 fewer calls than caching across the same horizon. Its decisions changed future opportunities, so this second saving includes path changes. Calls are distinct from external peer questions, which were matched every frame. The count reduction does not measure latency, cost in dollars or model quality.

## Use and verification

Choose `partners.CachedCouncil` to preserve always-consult ordering, `partners.LearnedCouncil` for first replies or `partners.ConfirmedCouncil` for delayed grades. Use `Advice(group)` to inspect a copy of the decision and counters before an eligible query. Only `Consult` authorizes `Propose`. `Cached` indicates that a previous consultation set the order. The Nectere adapter only calls the second swarm on invitation. In the [scripted run](https://github.com/WillBeebe/nectere/blob/71b66b7da3b6fa1c007e66592b1c8eac5b85da95/experiments/consilium/invitations.json) the focal group used 33 actual exchanges with always, five with caching and three with either learner.

Only submit complete training windows to `Practice`. Keep one owner for each ordered stream. `Advice` and `Routes` cannot train the gate. Use separate engines for evaluation. Keep each digest outside its room and resume with the same strategy. The delayed room is marked to prevent reinterpretation of grades. Pending choices count toward costs immediately. One grade remained pending in the sustained panel and three in the interruption panel. The [first network's resumed room](results/confirmation-sustained-final0.json) stores practice evidence, local preferences and decision state. All primary readers resumed at the midpoint and matched both subsequent routes and final bytes against uninterrupted copies.

Run `make invite` with Go 1.26+ to replay all panels and historical controls, verify saved evidence, run tests under the race detector and run vet. With `FARIC` set, `make invite-page` checks policy generation and emits `build/Invite.html`. The [reader tests](invitation_test.go) cover reward timing, eligibility, reloading a pending grade and ignoring unasked peers. [Accounting tests](../study/invite_test.go) check all denominators and costs.
