# Dynamic expertise protocol

Freeze before collecting model replies. Start a cold Qwen3 8B Q8_0 reader with a published history. Test how long it takes the reader plus Memoria to redirect trust. No training, cross-request attention or outcome feedback inside a prompt. Separate the language model's source choice from numeric Fari routing.

## Matched streams

Use 12 independent simulated networks, four anonymous forecasters, and weather, delivery and equipment tasks from the domain study. Each source predicts every event. Each domain has a 92% specialist. Other specialists have 54% accuracy outside their domain. A generalist stays at 74%. Simulate independent binary outcomes and independent error draws with a deterministic seeded generator (1379107 for roles and signals, 717121 for presentation). Balance roles in blocks of four networks. Generate 64 resolved events per domain for the starting memory. Score eight further events before a hidden change. Fork the same resolved history into three arms. Match the outcome and source error draws across branches at each tick.

* Stable keeps all roles unchanged for 24 more decisions.
* Rotation moves every specialist to a different domain for 24 decisions. The old leader drops to 54% and its replacement rises to 92%.
* Outage drops the original specialists to 20% in their respective domains for 24 decisions. The generalist is now best. Restore original skill for 24 more decisions, continuing the same memory.

The scorer knows the assignments. A decision at tick zero sees no post-change outcomes. Every tick the reader chooses in each topic before any event in that tick is resolved. Then publish all four contributors' grades under the resolved topics. A late or missing grade would delay learning. This study measures complete feedback with a one-tick delay.

## Arms

Reuse eight question forms per topic and site. Collect fresh Qwen classifications on all 288 distinct question instances. Reuse a classification only for an identical prompt. Compare a second fresh Qwen source choice on that predicted topic's last 16 resolved events against Qwen using all available history. Keep the same question, anonymous contributor order and decision rule across arms. Vary A–D assignments between decisions, balancing positions every four ticks. Hide source predictions, outcomes, change points, branch names, correct topic and roles. Shuffle inference jobs by prompt digest. Greedy decoding, 20 new tokens, exact uppercase letter after trimming. Invalid replies count as wrong and break streaks.

Also run deterministic Fari on the same predicted topic with frozen pre-change counts, lifetime counts and rolling windows of 4, 8, 16 and 32. Resolve tied counts by stable source ID. Include a 16-event control with the supplied topic. Report the fraction of best-source choices and actual correct forecasts separately. Synthetic expertise is controlled. This cannot establish real-world performance.

## Endpoints

Primary measure per network and topic is the number of already resolved new events at the **third consecutive choice of the new best source**. Earliest possible value 2, last 23. Report the median across all 36 streams, treating unreached as beyond follow-up, plus counts by 8, 12, 16 and 23. Report a median only when the observed distribution reaches 50%. Count progress toward the new phase from zero, including if a source was already selected before a change. Also show the subset with the old best selected on the final pre-change decision. Distinguish abandoning a failed specialist from reaching the best replacement. Report return to the original specialist after recovery.

Score false redirects in stable streams as three successive picks of the same wrong source, and report any switch frequency separately. Show pre-change and final eight decision performance, paired forecast gains/losses against lifetime, and sustained rates by elapsed outcomes. A streak is a behavioral measure. It does not establish permanent convergence. Domains within a network, repeated question forms, and matched forks are correlated.
