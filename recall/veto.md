# Follow-up locked after the first experiment

Over the first 1,000 decisions after a non-return the cautious reader used 288 of 2,048 stale pairs at least once. This motivated a stricter experiment on **new seeds 170000–170127**. Retain all four endings and 128 independent peer tasks per round. No seed in this follow-up is used for tuning.

Try an opening threshold of 16,384, eight times the earlier cautious threshold. An extra factor of eight is intended to make repeated false starts rarer. Reuse the release threshold of four. In addition to the original slow reader, compare three matched variants.

* **Add only** keeps the earlier rule, increasing just the opening threshold.
* **Veto** tracks the same fresh score continuously. While a pair has never earned an archive entry it follows the slow graph. Once archived, require fresh support even if the slow graph still recommends sharing. This allows a stale recommendation from either source to be blocked.
* **Fresh only** runs the continuous score for all pairs without waiting for history or consulting the slow graph to vote.

Keep the full strict deadline, increase the challenge to at most 5% of stale pairs **ever** used in the next 1,000 decisions in each of the stay and partial worlds, and still require 50% strict recovery on real returns. This is a finite-window point estimate. Report raw counts, accuracy, peer cost, partial recovery, and the identical 19-round decoy separately. The study cannot establish zero risk.
