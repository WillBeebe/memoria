# How much does word length tell us?

A fresh reader gets a pinned Memoria snapshot and the number of queries
for each of nine contexts. Its task is to estimate the length class of the
next word given the length classes of two preceding words. The experiment
measures a narrow statistical pattern. A low loss does not establish that
the reader can reproduce a passage or understand its meaning.

## What enters memory

Use a zero-value `Study` and call `Add(id, text)` with consecutive IDs
from 1. Reserve the last quarter by byte count, rounding the cut back to
the beginning of the preceding run of letters if necessary. Keep front
matter and other formatting. A word is a maximal run of Unicode letters.
Count letters, so punctuation, digits, apostrophes and hyphens separate
words. The three classes are 1–3, 4–5 and 6 or more letters.

On each side of the split, form disjoint triples starting at the first
word. Sample twelve triples without replacement using reservoir sampling.
The Go PCG seeds are (book ID, 0) for training and (book ID, 1) for probes.
Each triple supplies two context classes and one outcome. Disjoint triples
keep a probe answer from becoming the next public context. If either side
has fewer than 36 words, `Add` returns `ErrTooShort` and the ID remains free.

Only training triples enter `bank.Learn`. One contribution per book goes
into `books-word-length-v1`. The [shared Fari policy](../../../shared.fari)
defines the 27 counters and unit priors. The host keeps 27 separate
held-out counts for scoring. Each book requires one scan and two small
reservoirs. The publisher retains writer IDs until each publication.

## Checkpoint and transfer

Call `q, err := study.Publish(dir)` after each prefix. Reuse the same study
and directory to extend the previous pin. The cumulative `Request` contains
the pin, writer count and nine public context frequencies. Pass its JSON
and the single file `books-word-length-v1/<pin>.json` to the fresh reader.
Run `f, err := predict.Read(root, q)` there and send the JSON forecast back.
Only the host calls `study.Score(f)`, before adding further books.
The tests exercise transfer through an in-memory filesystem restricted to
the single snapshot. Process and filesystem isolation belong to the host.

Report mean negative log probability in bits per held-out outcome.
Lower is better. Compare all three estimates on the same outcomes.

| Field | Probability for class k |
|---|---|
| `context_bits` | (training count for k in this context + 1) / (context count + 3) |
| `global_bits` | (training count for k across contexts + 1) / (all training observations + 3) |
| `blind_bits` | 1/3 |

The comparison to the pooled model isolates whether the two preceding
classes help. The reader has seen samples from earlier parts of the same
books. Boilerplate, editions with overlapping text, repeated passages and
changes in the mix of books can affect the scores. The cumulative panels
share probes, so each checkpoint is a descriptive measurement.

## Verification

Run from the Memoria checkout.

```sh
go test -race -short ./cogito/books/predict
go test -run '^$' -bench BenchmarkAdd -benchmem ./cogito/books/predict
```

The isolation fixture assigns six short answers to two short words and
six long answers to two long words. Swapping the held answers leaves the
snapshot, request and forecast identical. The contextual loss changes
from log₂(9/7) to log₂(9) bits. The pooled loss stays at log₂(15/7).
A second fixture exercises incremental publication at 1, 1,000 and 10,000
writers and checks that the first pin still works. These fixtures test
the implementation. The [book protocol](../protocol.md) defines the corpus
experiment.
