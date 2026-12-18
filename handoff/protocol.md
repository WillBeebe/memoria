# Frozen design for numeric transfer

One new synthetic panel. In 32 rooms each of nine suffixes has a uniformly chosen favorite. It wins with probability 0.75 and the other two symbols each have probability 0.125. Reserve 32 full histories per suffix before building any contributions. Pair rooms on identical test histories. Sample four test outcomes per room and suffix. Never give the answers or room IDs to a model.

The frozen Qwen3 14B Q8_0 reads 16 distinct training histories per room and suffix. Each forecast uses a disjoint draw of 12 outcomes shown as percentages with five decimal places. Keep only one hard A/B/C vote per forecast in the library. Evaluate nested prefixes of 1, 2, 4, 8 and 16 votes per cell. Total 4,608 votes from 55,296 observations. The Qwen3 8B Q8_0 starts separately and sees only the six symbols on its first turn. No gradients, chat history, test feedback or shared KV state.

Primary arm at 16 votes uses the 8B's three first-token logits z. The Fari reader adds log((votes[k]+1)/(N+3)) to each z[k] before choosing the maximum. Equivalently, multiply the 8B softmax by the smoothed vote distribution and normalize. No fit or weight selection. Compare with bare 8B, the same handoff with paired rooms swapped, teacher plurality alone, exact observation counts alone, and at full size a text rendering of the same vote shares. Record ties with first-letter tie breaking, mean log loss in nats and accuracy on 1,152 draws. Check drift by rotating the hidden favorite. Report paired differences by flipping the 16 independent room pairs. All scale comparisons reuse outcomes. Distinguish agent-plus-memory gains from additional value of the 8B over direct lookup.

## Validation after the first panel

The unscaled student frequently overruled a reliable plurality. On discovery, among T = 1, 2, 4, 8, 16, 32, T = 8 was the smallest temperature to match the highest accuracy. Freeze T = 8 before scoring another 32 rooms. Divide the 8B logits by T before softmax and leave vote counts unchanged. Count decisions differing from the bank. This is an external adjustment at inference. The 8B has no privileged information about the room and may add nothing.

Use new room rules, observations and outcomes (seeds 613021, 290731, 52213), new teacher histories sampled from the same training pool (seed 562783), identical held-out prefix vocabulary and matching. Restart both processes. No text rerun is needed for validation of the numeric rule. Track the original T = 1 and all direct baselines. Keep both independent libraries available as separate snapshots.
