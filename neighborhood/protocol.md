# Forecasting a neighboring group

Freeze before scoring. Build a hierarchy of 1,024 neighborhoods with 16 nodes each. At each of four levels a peer watches its next sibling in a ring. A leaf measures the count of late nodes in its neighboring neighborhood. Each successive level models the count of distinct unexplained child reports in the group next door. Siblings share a parent. There are 128 groups, 16 districts and two zones. Only a zone report wakes the root. A tick is a complete observation window. Silence on a complete channel counts as zero. An incomplete window cannot clear a suspicion or train the model.

## Fit

Fit the bottom level first, then freeze it before collecting the level above it. For each address in the neighborhood room record 1,024 complete calibration windows with its own schedule off and 256 with its schedule on. In each window draw the underlying lower levels with their own activity. Isolate the target from higher-level disruptions for calibration. Store counts only and derive nearest-rank 99th percentiles from them. Fit the central comparator on another 2,048 training windows with all levels active. Training uses streams below 40000. Seal and reload memory in a separate process. Never train on forecasts, missing observations or test incidents.

## Decisions and controls

A reader checks the routine upper limit. Above the leaf level require at least two distinct child reports in the same window. If the observation fits a learned scheduled range, ask for the current schedule. Only a positive reply within the learned limit explains it. Otherwise send one unresolved report to the next level. Deduplicate by subject and window. Skip a question when even a scheduled operation cannot explain the count. Compare with asking on every reading, covering exactly the same decisions. Withhold schedules using the same frozen predictions as a stress test. Also compare with a central reader receiving all unresolved leaf reports and waking above its own fitted count limit.

## Held-out evaluation

Use 32 independent streams starting at 50000, each with 1,000 ticks. Compare the untouched stream with matched perturbations under identical random draws. In each ten ticks inject one single-neighborhood slowdown, one group, one district, one zone, one scattered event hitting one neighborhood per group, and one zone slowdown coincident with a real scheduled operation at that zone. Use the same scheduled operation in its control. The other four ticks are unmodified. Hide intervention identity and scope from monitors. All faults add 450 per thousand to node lateness probability, capped at 1. Levels see the same-tick observations only.

Count first escalation at the affected address at each scale, wakes at the root, matched new root wakes, paired suppression, questions and total reports. Record empty upper checks avoided, keeping the leaf scans visible. For the scattered event any root wake counts. Treat a root wake for a local incident as spillover. Compare breadth, quiet traffic and missed detections. A useful hierarchy should reduce central traffic by at least 90%, catch at least 95% of zone incidents and save questions without changing any always-ask decisions. Publish failures, especially scattered events and real disruptions during scheduled work. No latency or power inference from logical clocks.
