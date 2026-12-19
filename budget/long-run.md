# The 10,000-round test

**A short burst of exploration paid off. Continuous probing did not.** Across 256 simulated networks and four matched futures, the reader that stopped forcing visits after 96 rounds overtook the no-probe reader in cumulative accuracy at round 150. It stayed ahead through round 10,000.

At round 96 the early explorer trailed by 8,283 correct forecasts. By round 149 the deficit was 13. At round 150 it led by 101. It ended with **64,496,624 versus 64,308,249 correct forecasts** out of 81,920,000 per policy. The 0.230 percentage point gain had a paired 95% interval of +0.114 to +0.349. This is an aggregate crossing. Individual networks can behave differently.

## The original question and the extra comparison

We [froze the extension](horizon.md) before scoring, including the decision to try stopping at the old endpoint. The original seven policies continue their exact [96-round histories](README.md). The eighth follows current risk for 96 scored rounds, then always consults the leader. All readers keep updating the last eight verified grades per source. Even the reader with no forced probes may switch leaders following errors.

Each network has eight topics. A forced probe replaces the chosen topic's leader with the least recently visited alternative for that forecast. Current risk prioritizes the most likely leader error and reserves every fourth round for the oldest topic. The primary test asked whether this policy would eventually beat no probes. **It never led on pooled accuracy after round 96** and finished 4.020 points behind (95% interval −4.173 to −3.866). It still beat a fixed rotation by 1.268 points. The early cutoff was a separate diagnostic.

| Cumulative accuracy | 96 | 250 | 500 | 1,000 | 2,000 | 5,000 | 10,000 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Stop after 96 | 71.03% | 74.66% | 76.29% | 77.24% | 77.93% | 78.53% | 78.73% |
| No forced probes | 72.08% | 74.02% | 75.48% | 76.46% | 77.31% | 78.14% | 78.50% |
| Every fourth round | 71.70% | 74.00% | 75.34% | 76.00% | 76.33% | 76.54% | 76.60% |
| Optional | 71.55% | 73.97% | 75.29% | 75.79% | 76.12% | 76.26% | 76.29% |
| Risk without trend | 70.90% | 73.10% | 73.85% | 74.19% | 74.42% | 74.51% | 74.54% |
| Current risk | 71.03% | 73.13% | 73.84% | 74.15% | 74.37% | 74.46% | 74.48% |
| Rising risk | 70.21% | 72.20% | 72.86% | 73.13% | 73.33% | 73.42% | 73.44% |
| Fixed rotation | 69.70% | 71.85% | 72.60% | 72.91% | 73.13% | 73.20% | 73.21% |

## Where the advantage came from

| Matched future | Lasting lead for early probes | Early probes minus none | Additional correct forecasts |
| --- | ---: | ---: | ---: |
| Silent improvement | 190 | +0.665 points | +136,112 |
| Abrupt replacement | 104 | +0.184 points | +37,700 |
| Gradual replacement | 110 | +0.206 points | +42,265 |
| Stable | Never | −0.135 points | −27,702 |

Silent improvement accounted for 72% of the net gain. Only the previously weakest source improved, from 38% to 94%. The incumbent stayed at 78%. By round 10,000 the early explorer had adopted that improved source at least once in 497 of 512 cases. The no-probe reader did so in 439. Over the last 1,000 rounds they chose that source on 95.49% and 84.64% of visits to those topics, respectively.

Adoption requires five selections within a complete eight-round window after onset. Over 10,000 rounds a lucky streak can qualify even a poor source. In stable worlds, continuous risk probing met that threshold for **all 512 weak sources** at least once, yet selected them only 5.45% of the time in the final 1,000 rounds. Late usage helps distinguish a brief streak from a lasting preference.

Across all futures, early exploration gained 270,367 correct forecasts on the two marked topics and lost 81,992 on the other six. Continuous risk probing lost 2,996,068 on those six alone. The published counts use only chosen grades.

## What this establishes

The permanent shifts begin in scored rounds 17–40, counting from one. Gradual changes finish within 16 rounds of onset. There are no late shifts. The cutoff therefore leaves time to observe every change, and 96 is simply the previous endpoint. We have not established an optimal stopping time, or that stopping forever works when specialties keep changing. The frozen bank continues to use its original short-horizon estimates. No language model or shared weights were retrained.

The paired percentile intervals resample 256 networks 10,000 times, preserving all forks and policies together. Crossings are descriptive and secondary comparisons have no multiple-testing correction. The original 96 rounds are reused. Extending a history is not independent replication.

The [repeated-change study](../renewal/README.md) tests a rule that reopens exploration when mistakes accumulate.

## Reproduce

* Run `make horizon` from the repository root with Node 22+ and Python 3.10+. Allow roughly 0.7 GB for ignored outputs in `build/horizon/`. Up to four local workers simulate the 8,192 histories. The first 64 round-robin rounds are unscored.
* [The generator](horizon.cjs) extends the original stream. [The independent audit](horizon-audit.cjs) reconstructs the assignments, history windows, priority scores, probes and grades for all 655,360,000 scored decisions. Both check the old prefix digest and the new policy's shared prefix. The audit also checks silent and stable choices through first contact.
* `make horizon-check` reuses those local traces to rerun the audit and [paired analysis](horizon.py), then compares the [published scores](results/horizon.json) byte for byte. Each progress row contains cumulative hits, marked-topic hits, probe count and topics ever adopted. Each comparison gives the point estimate and lower and upper bounds. The curve contains sampled cumulative counts. Crossings use every round.
* `make test` runs one complete network and checks the tables against the original study. `make verify` also builds the interactive report at `build/Horizon.html` from the saved scores. The full run is opt-in. No external services are needed.
