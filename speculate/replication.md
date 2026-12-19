# Replicating rare incidents

Keep the bank, forecasts, graph, controls, thresholds and incident timing from the [short-horizon study](followup.md). Run 100 new panels indexed from zero. On panel j, use seeds 450000 + 1000j through 450999 + 1000j. Slow the ten signals with observer index modulo 100 equal to j. Each of the original 1,000 observers sees one disruption and 99 normal paths. Compare 99.9% short and long predictions on the same signals.

Measure first wakes during steps 401–600 by affected and unaffected observer. Count each observer once per panel. Score misses at 200 steps for the median and report misses separately. Count arrivals at the first possible receipt. Also measure every check, wake, replan, top-12 hit, queue tick and untouched observer over the whole session. Preserve each panel for inspection. This tests fresh draws on the same synthetic graph and incident mechanism. These panels share a bank and observer identities.
