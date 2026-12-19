# Can a former partner earn trust again within 20 rounds?

Freeze the design before running any new seed. Develop on 150000–150031. Test once on 160000–160255. Generate 10,000 decisions per domain from the [previous generator](../links/protocol.md), keeping the anonymous permutation, aligned roles, hidden jittered dates and one selected grade per domain. No date or partner labels enter a policy. Score the same 8 lost links per network, including failures to learn or separate.

## Four matched endings

Start with ABCD / EFG / H, then ABE / CF / DGH. Each ending uses an identical history up to the second boundary. All labels are for scoring.

* Return to the original partition.
* Stay with the second partition, with newly drawn latent bits as at a return. Every formerly separated pair stays apart.
* Return only ABCD. Leave E, F, G and H separate. Five candidate pairs return and three stay stale.
* Replay the return exactly for 19 rounds, then revert to the second partition. The 20th decision must be identical to the real return. Measure the time needed to withdraw mistaken trust after the echo ends.

## Reader and comparisons

Keep the original slow link learner and its parameters. Remember any link that was active for 128 consecutive slow decisions. Store no grades in the archive. When the slow link is absent, accumulate fresh likelihood evidence for a shared latent bit versus two independent bits using the known simulator transition and emission rates. Start at one, floor at one, cap at four times the opening threshold. Drop an override below four. Never count an override toward archive eligibility. Reset the test while the slow link is on. Compare the unmodified original, the gated reader, and the same fast rule applied to any pair without an archive requirement.

First use the original grade stream. Separately measure extra evidence from 32 and 128 synthetic peers each round. Each peer solves a separate one-shot task with the same domain partition but independent fair group bits, reporting one noisy sign per domain, correct with probability 0.65. This matches the signed correctness of a uniformly random role under 70/40. The sign agreement likelihood ratio is 1.09 on agreement and 0.91 on disagreement. Peers run from the start, provide no original task answers and cost eight extra signs per peer per tick. No language model inference.

Select one threshold for the original stream and one shared by both peer budgets. Sweep 32, 128, 512 and 2048. For each budget require at most 5% stale sharing both on decision 20 and over the first 1,000 post-boundary decisions in the stay and partial endings. Maximize the mean fraction of true returning pairs stably on at 20 in the return ending over the applicable budgets, breaking ties by shorter mean capped onset delay, then lower threshold. If none qualify use the highest and state the failure. Freeze before evaluation.

## Measurements

The target is at least half of **all** true return pairs stably on at 20 with both stale rates within 5% on unseen stay and partial runs. Require a link to have been on in the last 64 decisions of the first phase, off in the last 64 of the second, and on at decision 20 and the following 63 decisions. Also report the immediate graph at decision 20 (19 fresh observations), any false use over 1,000 rounds and prediction accuracy. The persistence check uses hindsight.

For speed compare the **same pairs** across readers. Use the original reader's stable prior absence to define a common cohort, penalize missing prior absence in the competing reader at the cap. Find the first run of 64 correct decisions completed within 1,000 rounds, give both onset and confirmation times and count failures at 1,000 for each. The earlier 464 was a confirmation median pooled across both boundaries. Report medians, misses, paired differences with descriptive 95% normal intervals on independent networks, and the echo separately. No shortcuts based on when the experiment changes. Finite tests cannot guarantee that an old relationship will stay relevant.
