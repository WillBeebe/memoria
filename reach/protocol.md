# How much evidence fits a read budget?

Freeze this design before scoring. The separate [Qwen replay](../beam/conditional/README.md) motivated the question. Its results are already known. This new panel isolates access and verification with a deterministic reader.

## Task and separation

Generate a ring of 4,096, 65,536 or 1,048,576 records with unique random 64-bit keys. Each record contains its key, the next key and a digit from 0 through 9. Persist the records in shuffled order, then reopen them into eight logical shards. The low three key bits select the shard. Group by the low 15 bits for a fixed directory or use N/4 total buckets for a directory that scales with memory. Within a bucket use stored order. Index creation, storage and directory access are outside the read budget. Report the number of buckets so this extra resource is visible.

A query supplies a starting key and a length k. Sum the k successive digits starting there. Each accepted record reveals the next request. Keep one candidate at a time, an accumulator and constant routing and budget state. No trace, future keys, answer feedback or access to the generator in the reader. The external scorer compares every accepted key in order and the sum against the original ring after the decision. Record matching sums from wrong paths separately. A refusal consumes the reads already spent and counts as a failure.

Use Go math/rand/v2 PCG with seeds (1,2) for rings, (3,4) for shuffles and (5,6) for 1,024 uniform query starts with replacement. Reset per size. Pair starts across policies, directories, lengths and budgets. Draws sample the fixed ring, so cases can overlap. No training or parameter fitting.

## Policies and cost

Test every integer k from 1 to min(128,B) at B = 16, 64 and 256 candidate reads. Charge every record returned, including rejected and repeated candidates. Reserve one read for every remaining hop. Count transitions between owners separately. There is no parallel lookup or network timing in this simulation.

- Pooled verification spends spare reads on the current link until its full key matches.
- Fixed verification divides B evenly across k hops, allocating the remainder to earlier hops. Unused slots expire.
- First candidate follows the first record without checking its key.
- Home only uses pooled verification on the starting shard and abstains when it needs another owner.

The primary measure K95 is the longest consecutive prefix of tested lengths with at least 95% complete, correct paths and sums at every length. Zero means even one fact failed. Report the counts at the boundary and the first failing length. Mark a run reaching the test limit as censored. These are descriptive rates on this panel. Retain all counts in the replay and pin the full curves. Separate the policies' usage from their common cap. Test identity collisions, exhaustion, lucky sums and routing explicitly.

This measures serial access to structured evidence under a particular index, with exact references and trusted records. It cannot measure natural-language retrieval, tokens, model training, network performance or the authenticity of a record.
