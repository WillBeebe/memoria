# How many peer observations does a return need?

Lock before development. Reuse the [veto test](../recall/veto.md) on disjoint networks. Reserve seeds 180000–180023 for development and 190000–190127 for evaluation. Each has 10,000 decisions per domain, hidden identities and dates, the same eight domains and the same one selected grade each round. The original slow graph defines the timing cohort. Compare with **128 continuous peer tasks per round**, archive gating and a fixed opening score of 16,384. Also test fixed budgets of 16, 32, 64 and 96 with the same score rule.

## Cost

One peer task produces eight noisy signs on an independent one-shot problem with the same grouping. Every policy receives a prefix of the same potential signs. Choose and record that prefix length before observing any current grades or signs. Neither unrequested signs nor information about the hidden period may enter the reader. Count each task once across all 28 pairs. Cost is observed evidence, not the time to simulate potential outcomes, model inference, or a claim about the number of distinct machines. Report actual mean and peak, burst frequency, cost over the first 19 fresh observations and cost in the no-return control. Include all false alarms.

## Adaptive policy

A running disagreement score increases when multiple archived links receive evidence against their present states. For each archived pair add 2000 times the number of agreeing signs minus 1045 times the number requested if it is off, and negate if on. The midpoint of the expected agreement rates is 0.5225. Sum over pairs, floor the cumulative score at zero, and trigger at 70,000. For the next 48 rounds raise the budget and allow a smaller opening threshold. Reset disagreement during the burst. Keep the original score cap, exit threshold and archive rule. No advance notice of a change.

Sweep quiet budgets 8, 16, 32, peaks 64 and 96 and burst opening thresholds 128, 512, 2048. Choose the lowest observed mean cost across the return, stay and partial runs among policies with median onset at most 20, strict return rate at least 50% and stale-ever use at most 5% separately in stay and partial. Break ties by grid order. If none pass, prioritize stale safety, then strict rate. Freeze before evaluation. On test include a burst-only control retaining the original opening threshold, and a constant-budget version of the chosen threshold switch using the next multiple of eight above or equal to the development mean. This separates spending from a change in the decision rule.

## Outcomes

The first three groups are ABCD / EFG / H. They become ABE / CF / DGH at a hidden boundary. Of the eight lost pairs, all return in the main ending, none in stay, five in partial, and all return for just 19 observations in echo. Include a separate stress test where only CD returns (ABE / CD / F / GH). Do not select on echo or this last ending.

* Strict success requires sharing throughout the final 64 decisions before separation, absence throughout the final 64 before reunion, then sharing on decisions 20 through 83 after reunion. Decision 20 sees 19 new observations. Count every lost pair that returns, including those never learned.
* Measure median onset of the first run of 64 linked decisions completing by 1,000 on the original reader's stable-absence cohort. Assign 1,000 if a reader lacks prior stable absence or fails to complete. Also report the confirmation median. Use the same definition for withdrawal from the identical 19-round echo, among links still active on the first decision after the echo.
* Preserve the stricter safety test. At most 5% of stale pairs may be used even once in 1,000 rounds, separately for stay and partial. Also report stale use at decision 20 and the distinct single-return stress result.
* The practical target is a median of at most 20 with at least 50% strict return and both safety checks. Report whether the point median actually matches or beats the 128-task baseline. For a near-speed claim require the upper endpoint of a paired network bootstrap 95% interval on median delay minus baseline to be at most two rounds. Show the strict rate difference and overall prediction accuracy separately. Matching median latency alone does not establish equal performance.
