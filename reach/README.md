# How many facts can a decision use reliably?

**Sixteen linked records cleared 95% on all five million-record trials at 64 candidate reads.** Seventeen cleared that threshold on four of five. The reader held one candidate record at a time. Two choices determined how far it got under that cap. A larger directory reduced the work of finding each record. Letting hard lookups borrow the unused budget from easy ones more than doubled the number of links the reader could follow reliably.

[Protocol fixed before scoring](protocol.md) · [Archived results](summary.csv) · [Reader](reader.go) · [Compiled rule](policy.fari) · [Separate Qwen replay](../beam/conditional/README.md)

## A decision that needs all the evidence

Given one starting key, add the digits on the next *k* records, including the starting record. Every record contains the only reference to its successor available to the reader. Each lookup requests candidates one at a time from one of eight logical owners. Once the full key matches, the reader adds the digit and replaces the current key. The reader retains counters and a running sum. The experiment keeps the directory, records and independent scoring trace outside that working state.

The scorer requires every key in order and the correct sum. An abstention counts as a miss. **K95** is the largest length for which that test passed on at least 973 of 1,024 starts at every length from one through K95. We test up to the smaller of 128 and the read budget. A zero means the policy missed the threshold on one record.

## Results on the original panel

Each cell gives K95 for a cap on the number of candidate records read per decision. Rejected records and repeat reads count. The scaled directory has one bucket per four stored records. The fixed directory has 32,768 buckets regardless of memory size.

| Stored records | Directory | Read allocation | 16 reads | 64 reads | 256 reads |
|---:|---|---|---:|---:|---:|
| 4,096 | Fixed | Pooled | 14 | 57 | ≥128 |
| 65,536 | Fixed | Pooled | 5 | 26 | 117 |
| 1,048,576 | Fixed | Pooled | 0 | 2 | 11 |
| 4,096 | Scaled | Pooled | 3 | 17 | 76 |
| 65,536 | Scaled | Pooled | 3 | 16 | 76 |
| 1,048,576 | Scaled | Pooled | 3 | 17 | 76 |
| 1,048,576 | Scaled | Fixed per link | 2 | 7 | 26 |

The directory is a separate resource. At one million records, going from 32,768 to 262,144 buckets costs eight times as many directory entries. With uniformly distributed keys and shuffled candidates, the expected cost to find one key is approximately 1 + (N − 1) / (2 × buckets). Each other record can land in the same bucket and precede the desired record. This predicts about 17 reads with the smaller directory and three with the larger one. A full key-to-record index would change the task again.

### What went wrong at 17 links?

On the original million-record ring with the scaled index and a 64-read cap, the pooled reader completed 977 of 1,024 paths. It abstained on 47, averaging 50.8 reads and 14.0 owner changes across all attempts. The fixed allocation completed nine paths at that length. It had to stop on a difficult link even when earlier steps had saved enough reads. Both had the same ceiling, but early exits reduced the fixed reader's actual spending.

Restricting reads to the starting owner brought K95 down to one. Following the first candidate without checking its key produced **35 matching sums from zero correct paths** at length 17. Checking only the answer would credit those guesses. The compiled rule reserves one read for every later step and enforces the local or pooled allocation. A key match checks identity against a trusted snapshot. It cannot attest to the truth of the digit.

### Fresh rings

After seeing the original result we repeated the 64-read comparison on four new million-record rings, adding 10, 20, 30 and 40 to all generator seeds. These follow-ups use new keys, digits, traversal order and starting queries. Each count below is out of 1,024. The last four columns use the scaled directory.

| Seed offset | Pooled K95, fixed index | Fixed quota K95, scaled index | Pooled K95, scaled index | Pooled exact at 16 | Pooled exact at 17 |
|---:|---:|---:|---:|---:|---:|
| 0 | 2 | 7 | 17 | 1,009 | 977 |
| 10 | 2 | 7 | 17 | 1,009 | 983 |
| 20 | 2 | 7 | 16 | 999 | 970 |
| 30 | 2 | 7 | 17 | 1,002 | 973 |
| 40 | 2 | 7 | 17 | 1,010 | 984 |

These are observed rates. Starts can overlap, and each configuration uses the same starts across lengths. A new workload may cross the threshold elsewhere.

## Reproduce offline

From the repository root with Go 1.26 or newer, run `make reach`. It generates shuffled 17-byte records, reopens each snapshot into both directories and compares the 88 summaries and full curve digests with the archive. The final snapshot remains in ignored build output. The summary marks the test ceiling with empty failure fields. Each digest covers the corresponding ordered CSV rows, including line endings and excluding the header. Inspect the full 6,016 rows in `build/reach/curves.csv`. For example, this selects the original pooled series at 64 reads with the larger index.

```sh
awk -F, 'NR == 1 || ($1 == 0 && $2 == 1048576 && $3 == 262144 && $4 == 64 && $5 == "pooled")' build/reach/curves.csv
```

Use `make reach-policy` with faric v5.0.0 on PATH to verify the generated Go against the Fari source. Ordinary Go tests check the source pin, all 32 combinations of the decision inputs, independent rank costs, a lucky answer, refusals and the complete panel. The short suite skips the large replay.

This study measures record reads for a streaming sum with exact references. It excludes index construction, directory probes, memory traffic within the index, network time, training and model tokens. Eight owners run in one process. Neither a book corpus nor a live reasoning model was used. For the distinct tradeoff between record reads and sequential waits, run `make conditional` with Node 22+ to replay recorded Qwen3 8B scores. Neither experiment changes live scheduling or writes observations to the predictive bank.
