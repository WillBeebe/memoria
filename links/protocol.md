# Learning whom to share with

Reserve seeds 130000–130063 for development and 140000–140255 for evaluation before generating histories. Run 10,000 synchronous rounds per seed. Start cold. Count every decision. This is a new synthetic prediction task. The earlier [domain study](../localtrust/README.md) provided a map and only a few informative changes per topic. Here we give each domain a recurring local signal so a relationship can actually be tested many times.

## Information boundary

Eight anonymous domains each have two contributors with stable, aligned roles 0 and 1. A secret bit determines the better role. Conditional on that bit, the better role hits 70% and the other hits 40%, independently per domain, role and tick. These probabilities and aligned roles are assumptions. Every group has its own fair starting bit that flips with probability 1/24 per tick. At a reconfiguration start fresh independent bits. Permute domain identities per seed. Generate both potential grades in advance and use identical worlds for all policies. Seal eight decisions before revealing the eight selected binary grades. No counterfactuals, clock hints, regime flags, group sizes, pair identities or labels enter the learner. No extra probes.

Compare isolated traces, unconditional pooling, learned links frozen after 2,000 observations per domain (traces keep updating), and live links. Compute local evidence (2 × choice − 1) × (100 × grade − 55), with expected value +15 or −15 regardless of which contributor was tried. Smooth it locally with retention 4/5. Score each undirected pair using the mean of the two cross-predictions, each the sign of one domain's trace *before* the tick times the other's new evidence. Decay old scores, open above a high threshold and close below a lower threshold. Only raw local traces travel one hop. Pooling is used for decisions only. No learned link can vote for itself through an imported trace.

## Worlds

* **Reunion** starts with ABCD / EFG / H, changes to ABE / CF / DGH, then restores the first partition. Use boundaries 3300 and 6600 plus independent uniform integer jitter from −200 to +200. Letters are for scoring after undoing the random permutation. Some pairs stay together, some separate, others meet for the first time.
* **Independent** keeps all eight domains separate throughout. **Common** makes all eight share one bit throughout. Report the cost of guessing a structure in each extreme.
* **Rapid** redraws a random partition into two groups of four every 400 rounds. This is a stress test of the time needed to learn. Use the same settings on all panels.

## Decision rules

Use only development reunion runs to choose between decay times 192, 384, 640 rounds and open/close thresholds 4/2, 5/3, 6/4. Maximize total hits among settings with at most 5% false links among unrelated pair-rounds in the final 512 decisions of each period, or minimize that false rate if none qualifies. Break ties in grid order. Commit settings before evaluating.

The primary test is paired accuracy on reunion versus each of the three controls. Report differences in percentage points with descriptive 95% normal intervals across **networks**, using paired standard errors. Require positive lower bounds against all three for a predictive advantage. Keep negative control results visible. Report precision, recall and false positive rate of links over all decision rounds and over the last 512 of each long period. Count a link only if it was used for the decision, before seeing grades.

For reunion measure a strict round trip. Of the original pairs that separate and return, count those active throughout the last 64 decisions before the split, then absent throughout the last 64 before reunion, then active throughout the last 64 at the end. Show each denominator including all eligible pairs. At each boundary measure time to the first 64 consecutive correct decisions about a changed link, conditional on a stable old decision over the previous 64. Count through the confirming decision, cap at 1,000 and report failures separately. A quick crossing need not persist. Report accuracy during the mixed middle as well as the whole run. Controls receive no feedback from the live policy. These tests concern a synthetic Fari reader, without language model calls.
