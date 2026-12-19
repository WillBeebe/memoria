# Evidence on demand

**Memoria matched the 128-task reader's 17-round median when eight partnerships returned together.** It bought 34.55 peer tasks per round averaged across full, partial and no-return scenarios. This saved **73.0%** of the peer observations with a peak of 96. The same policy took 47 rounds when only one pair returned. The comparison used 128 new networks of 10,000 rounds each and entirely synthetic observations.

## What changed

The [previous reader](../recall/README.md) continually updates the evidence for each pair. After 128 consecutive decisions on the ordinary graph the pair is remembered. For remembered partners the evidence can reopen a link or block an obsolete one. The new [Fari policy](../recall/memory.fari) also decides how many signs to request for its next decision.

Each peer task supplies eight signs on a separate one-shot problem with the same hidden groups. Related domains agree with probability 0.545 and unrelated domains agree with probability 0.5. A remembered pair that is apart builds evidence of a change when it agrees more than halfway between those two rates. A linked pair does the reverse. The reader sums the disagreement with its current graph and accumulates that sum with a floor of zero.

* In ordinary rounds, ask for 32 tasks. For a separated pair the increment is 2,000 times the number of agreements minus 1,045 times the number of tasks. Reverse its sign for a connected pair. Each observation contributes −45 in expectation when the relationship is correctly classified and +45 when it is wrong.
* At 70,000 accumulated disagreement, spend 96 tasks during each of the next 48 rounds and temporarily lower the opening score from 16,384 to 512. Then resume monitoring from zero. The closing score stays at four. The reader gets no hint about when or how many partners will change.
* All eight choices and the budget are fixed before revealing any selected grades or peer signs. The reader still receives eight local grades per round. Savings refer to requested peer evidence. They do not measure wall time, the cost of generating possible outcomes for this test or a deployed inference bill.

We [reserved all seeds](protocol.md), ran [18 development settings](results/dev.json) on 24 separate networks and [froze the choice](frozen.md) before looking at evaluation data. The experiment measures matched simulated tasks with aligned roles and independent peer problems. It does not establish how much evidence is available from a set of correlated language models.

## Speed, cost and mistakes

The hidden groups start at ABCD / EFG / H, then switch to ABE / CF / DGH. Eight pairs have separated. A second change produces five possible endings. The simulation permutes identities and jitters both dates. The letters are for scoring. All readers start cold and see the same potential outcomes, with smaller budgets buying a prefix of the larger reader's sign batch.

| What returns | Adaptive mean tasks | First 19 observations | Adaptive median onset | Fixed 128 median onset | Adaptive strict returns | Fixed 128 strict returns |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| All eight pairs | 34.68 | 79.47 | 17 | 17 | 698 / 1,024 | 672 / 1,024 |
| Five pairs within ABCD | 34.67 | 66.42 | 20 | 18 | 334 / 640 | 412 / 640 |
| Just CD | 34.32 | 36.84 | 47 | 18 | 10 / 128 | 87 / 128 |
| None | 34.31 | 34.24 | — | — | — | — |

The strict test counts a link only if it was present throughout the final 64 decisions before separation, absent throughout the final 64 before return, then present on decisions 20 through 83. Decision 20 can use only 19 new observations. That window accounts for 19 of 10,000 rounds. For broad returns the adaptive reader spent 79.47 tasks per round there, saving **37.9%** during the critical window, and 34.59 over the other 9,981 rounds. It used the larger budget in 4.19% of rounds in that ending.

The timing cohort contains the 1,013 returning pairs that were stably absent in the original slow reader. Median onset dates the first decision of a 64-decision run. Confirmation took a median 80 rounds for both readers. One adaptive case and zero fixed cases were scored at the 1,000-round cap because prior absence or timely confirmation failed. The paired 95% bootstrap interval for the adaptive minus fixed median was −2 to 0 rounds, within the two-round margin. The strict difference was +2.54 percentage points [−0.59, +5.66]. That interval includes zero. These are 4,000 paired resamples of networks, retaining all pairs within each network.

**Mistakes increased.** When nobody returned, the adaptive reader used 15 of 1,024 stale pairs (1.46%) at least once in 1,000 rounds. Fixed 128 used 8 (0.78%). When five pairs returned, the corresponding counts were 13/384 (3.39%) and 3/384 (0.78%). Both readers cleared the 5% limit on each primary control. In the single-pair stress case 20 of 896 stale pairs were used by the adaptive reader versus 7 by the fixed reader. The alert pools evidence across relationships. When changes are sparse, the correctly classified majority can drown out a genuine return.

In the deceptive ending all pairs returned for exactly 19 observations. We verified identical decisions, masks and budgets through decision 20. Both readers began sustained withdrawal after a median 18 decisions from the break among links active at that point. None of those links was still active on the 100th decision after the break.

## What actually helped?

| Reader | Mean tasks on full return | Median onset | Strict by 20 / 1,024 | Correct predictions |
| --- | ---: | ---: | ---: | ---: |
| Fixed 16 | 16 | 104 | 3 | 64.253% |
| Fixed 32 | 32 | 58 | 10 | 64.289% |
| Fixed 64 | 64 | 31 | 150 | 64.305% |
| Fixed 96 | 96 | 22 | 430 | 64.312% |
| Fixed 128 | 128 | 17 | 672 | 64.317% |
| Adaptive | 34.68 | 17 | 698 | 64.312% |
| Burst only, keep original threshold | 34.68 | 25 | 292 | 64.310% |
| Change threshold at fixed 40 | 40 | 28 | 289 | 64.299% |
| Change threshold at fixed 96 | 96 | 14 | 806 | 64.314% |
| Cautious bursts, threshold 2,048 | 34.68 | 20 | 538 | 64.311% |

Using both changes mattered at a low average cost. At fixed 96, changing the threshold was fastest in the broad-return test and also reached a 20-round median for the single returning pair. The adaptive reader made 512 fewer correct predictions than fixed 128 across 10,240,000 broad-return decisions. The earlier 18-round figure was on a different seed panel.

## Run it

The checked-in runtime works with Node 22 or newer. The statistical comparison uses standard-library Python. Run from the repository root.

```sh
node efficiency/test.cjs
make efficiency-development
make efficiency
# With FARIC pointing at the Fari compiler
node efficiency/view.cjs
```

Open `build/Efficiency.html` to compare the five endings. The [score file](results/score.json) includes counts and trace digests. The full replay independently reconstructs the choices, selected grades, active links, burst timing and exact budgets. Tests change the unused signs and restore snapshots even inside bursts.

To exercise the reader with real input, call `reader({peers:32, high:16384, gated:true, continuous:true, burst:{peak:96, opening:512}})` from [recall/reader.cjs](../recall/reader.cjs). Read `ticket.peers` from `decide()` before buying any signs. Resolve once using the selected grade byte and a domain-major `Uint32Array` with one or three words per domain respectively. Keep a consistent mapping between bit positions and tasks across domains. Never duplicate observations to fill a batch. Save the snapshot after resolution. It preserves the remaining burst length and disagreement score.
