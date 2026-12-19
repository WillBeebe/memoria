# Pre-scoring plan for learned exploration budgets

Question: can a cold Memoria reader use selective history to predict rising error risk and place a fixed number of probes where they improve future forecasts? All learning and testing are local. Freeze before scoring.

## Data and timing

* A network has eight topics and four anonymous contributors per topic. Independent topic assignments give probabilities 78%, 55%, 58% and 38%. Warm each topic with 64 individual round-robin consultations. Then score 96 rounds. All eight choices are sealed before any current grade is available. There is exactly one grade per topic and round, including warm-up. An exploration replaces the topic's recent leader with the least recently visited alternative. As in the selective study, rank by hits on each source's last eight consultations. Never observe unselected grades.
* Two randomly selected topics in each network have an unannounced onset between rounds 16 and 39 inclusive (zero based). Use matched futures sharing assignments, draws and onset. Stable has no change. Silent raises only the weakest source to 94%. Abrupt also drops the incumbent from 78% to 40%. Gradual linearly changes the same two rates over 16 rounds beginning at onset. Other topics stay fixed.
* Fit on 2,048 networks, alternating evenly across the four environments. Assign the probe independently and uniformly each round. Publish **only** aggregated counts and sums. Use a different process, fresh histories and a separate seed for the 256 evaluation networks and their four forks. Seeds are memoria-budget-learn-v1 and memoria-budget-eval-v1. Never adjust the frozen policy to the evaluation results.

## Candidate policies

Every budgeted strategy must probe exactly one out of eight topics per round. Secondary check with two probes. Each four-round block reserves its first round for the least recently probed topics in every adaptive policy to limit neglect. Otherwise the largest priority wins, breaking ties toward the longest wait and then topic index. Compare with an oldest-first fixed cycle, uniform random scheduling and no probes. No probes is a separate resource reference. The published Qwen age table may vote for testing each topic's challenger using both A/B orders averaged. This is a replay, not new inference.

Learn two scores on the randomized histories. Use the leader's wins (0–4, 5, 6, 7–8), win gap to the challenger (0–1, 2–3, 4+), age of the challenger (below 24 or at least 24) and whether the leader's newest four grades lost ground, tied or improved versus its older four. In each cell and action, store trial count, immediate hits and sum of correct forecasts in the eight rounds beginning with the decision. Omit incomplete windows. Shrink each cell toward its action's global mean with 64 pseudo-trials.

1. Risk ranks the predicted chance the leader misses now. Check squared probability error on observed leader grades in the independent randomized evaluation arm against constant historical risk and a score omitting the trend.
2. Value ranks the difference in expected correct forecasts over eight rounds, probe minus stay. Compare with value omitting trend, an untrained recent-decline rule and the Qwen votes. Marginalize the trend by pooling the counts. No independent access to hidden change times, roles or signal probabilities.

## Outcomes

Primary comparison: correct forecasts on all scored choices for learned eight-round value versus fixed cycle, equal weight per network and its four paired futures. Report paired 95% percentile bootstrap intervals resampling 256 whole networks (10,000 draws), and separate conditions. Also compare learned risk and no-trend value. Do not choose the winner first. Report the share of probes in the two affected topics in the first 16 rounds after onset, adoption of the improved source (five choices in a trailing eight within 56 post-onset rounds), and unchanged-network costs. On stable streams count false adoption of the previously weakest source using the same criterion. Probe concentration alone is not forecast quality.

Validate the exact budget and each claimed choice independently. Until the first post-onset consultation of a changed source, the corresponding stable and silent branches must have identical observable histories and choices. Never use advanced knowledge of eventual performance for live routing. All claims are conditional on simulated skills and immediate feedback.
