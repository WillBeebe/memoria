# A library from memory

Can one reader collect books over time and another start with the entire
library? **Yes for exact retrieval.** At 1, 1,000 and 10,000 books, a new
process opening the checkpoint returned exactly the same results as the
growing reader, including its mistakes. A final independent pass recovered
every byte of all 10,000 texts, verified against the original digests.

The [corpus](corpus/README.md) is a fixed selection of 10,000 distinct
English texts from [PG-19](https://github.com/google-deepmind/pg19).
It includes plays, volumes and periodical issues. Book one is the King
James Bible, an unusually large first book. The three sizes are nested.

## What lives in Memoria?

Four deterministic specialists handle distinct tasks. A writer stores
verified pages, an indexer records phrase locations, a read-only locator
returns passages, and a predictor estimates the length of the next word.
These are Go routines with shared Fari rules. They use no language model.
The graph layout and sampling interval are predefined. Book identities,
page references, phrase routes and statistical counts come from the data.

The [page store](library.go) and [phrase index](search.go) are new
experimental storage inside this package. They preserve the actual text
outside the existing predictive bank. The bank's 27 counters cannot
reproduce the books. Its [separate prediction study](predict/README.md)
tests a pattern learned from text. It holds out the final quarter of each
book and never consults the archive to answer a probe.

## How far does constant-time access go?

| Books | Text, routes and manifest | Fresh Go heap | Fresh open | Median verified page | P95 page |
|---:|---:|---:|---:|---:|---:|
| 1 | 4.79 MB | 1.43 MB | 2.71 ms | 3.57 µs | 5.33 µs |
| 1,000 | 442.57 MB | 106.37 MB | 294 ms | 3.50 µs | 4.93 µs |
| 10,000 | 4.18 GB | 887.80 MB | 4.87 s | 4.95 µs | 11.36 µs |

A **known book number and page** require two array offsets, one read of
up to 4,096 bytes and one page digest once the library is open. The work
per request is O(1) in book count. Reading k pages takes O(k) work.
Opening a checkpoint loads the directory and reconstructs a hash table
over every saved phrase pointer. Storage and startup grow with the corpus.
The fresh process does not load all the texts into its Go heap.

Times are one host run, using 4,096 queries with replacement per size
after an untimed pass over one passage per book. These are warm timings,
including the digest check. The fresh-open interval excludes process launch,
request transfer and the explicit GC before the heap measurement. The heap
excludes kernel file caching. Cumulative writer time was 59.74 seconds at
10,000, including both learning paths and freezing. It excludes loading
source files, probing, checking and starting the readers. The footprint
table uses decimal units and one checkpoint, excluding old versions and
the small prediction room. See [results](results.json) for raw counts,
live and fresh timings and separate byte totals.

**How many fit?** This implementation caps one index at 100 million
anchors and a manifest at 256 MiB. The 10,000 books used 20,705,711
anchors and 41,351,489 manifest bytes. Linear extrapolation at this mix
would reach the anchor limit near 48,000 books. That is an estimate, not a
tested maximum. More shards can increase capacity while introducing a
routing problem for unknown passages. The [native publisher](../../bank/publish.go)
also caps a room at one million contributions. Here each book contributes
one packet only to the predictor. The bank cap does not count archive pages.

## Where is this passage?

The locator gets raw quotation bytes, without a book or expected address.
For a hit, it must return the correct book, starting byte and the next
128 bytes after the cue. Each test uses one location per book. Individual
calls have no state. The host batches requests for transport, keeps the
scoring key separately and compares every returned continuation. Before
each new book entered the collection, its 36-word probe returned 36 wrong
locations across the run and abstained 9,964 times. Existing books sometimes
contain the same text.

| Books | 8 words correct / wrong / abstain | 36 words correct / wrong / abstain | Median 36-word search |
|---:|---:|---:|---:|
| 1 | 0 / 0 / 1 | 1 / 0 / 0 | 12.59 µs |
| 1,000 | 160 / 6 / 834 | 957 / 0 / 43 | 13.88 µs |
| 10,000 | 1,467 / 60 / 8,473 | 7,918 / 0 / 2,082 | 84.54 µs |

Every 32 words, the index stores a fingerprint of the next four words,
the book ID and the byte offset. A word here is a run of bytes between
ASCII whitespace separators. Matching uses the original punctuation,
case and whitespace. A 36-word cue spans an indexed start under every
alignment. An eight-word cue can miss the true location or point to a
different indexed copy. All 10,000 one-byte damage controls abstained.
Candidate matches require byte verification under the shared Fari admission
rule. The locator abstains if two checked locations match or if more than
64 candidates require inspection.

### A better route through the same index

Adding words alone hurt. Common phrases exhausted the candidate budget.
After seeing the first results we tested a different selection rule.
For each possible alignment, consider the four-word groups spaced 32
words apart. A real match must include all these groups. A missing group
rules out the alignment. Otherwise check the rarest group's locations.

| 10,000-book panel | 36 words, scan all | 100 words, scan all | 100 words, rarest per alignment |
|---|---:|---:|---:|
| Same starts | 7,918 | 4,265 | **9,844** |
| Second seed | 7,936 | 4,263 | **9,850** |

All remaining probes abstained. The second panel used new sampled starts
in the same books. On that panel, selection used 358,926 extra in-memory
list steps while cutting page reads from 550,171 to 13,005. The 64-location
cap stayed fixed. A cue in the first panel exceeded 2,048 bytes and counted
as an abstention for both longer methods. See [follow-up data](extension.json)
and the [protocol](protocol.md).

The library can exceed a reader's working context. A question still needs
enough clues to select evidence, enough space to hold it and a method for
reasoning over it. These tests measure literal continuation. They do not
measure semantic understanding, paraphrase retrieval or cross-book reasoning.

## Can a reader connect two or three books?

[The cross-book study](connect/README.md) tests a new reader at five
evidence budgets on this same archive. Seven words per source tied for
the best direct comparison score. A second experiment follows an author
from one book to a city or title in another, including what happened
when a writer was removed.

## What did the native counters learn?

On 120,000 held-out next-word length classes, the two-word contextual
forecast used **1.52234 bits** per outcome, compared with 1.54067 for
pooled frequencies and 1.58496 for uniform guessing. Lower is better.
The improvement over pooled counts is small. The three checkpoint panels
contain different mixes of books. Avoid inferring a learning curve from
their raw losses. The 10,000-book [native snapshot](counts/books-word-length-v1/6ecc90c07ed1fdf38e3202e18b13e8afd0696d12e5958e976abfe9fa8c627381.json)
uses 438 bytes, excluding the writer registry.

## Reproduce or use the library

Run from the Memoria root. Unit tests use small generated texts and the
saved count rooms. For the full run first follow [acquisition](corpus/README.md).
Allow about 11 GB for the source, downloads and one library. Use a fresh
directory for publication. The final version pin below can also open a
previously built library without the original corpus.

```sh
go test -race -short ./cogito/books/...
src="$HOME/.memoria-books"
dir="$HOME/.memoria-library"
go build -o /tmp/shelves ./cogito/books/cmd/shelves
/tmp/shelves -src "$src" -dir "$dir" > /tmp/results.json
pin=68054c309eb7ad9746903e6f3ec9a9cb5036fac588222ae199a14fc4dbebb12b
/tmp/shelves -role page -dir "$dir" -pin "$pin" -book 2 -page 0
/tmp/shelves -role extend -src "$src" -dir "$dir" -pin "$pin" | cmp - cogito/books/extension.json
```

Use `-role quote` with an exact excerpt on standard input to print the
next 128 bytes. For repeated lookups keep a single `books.Open` reader
and call `Page` or `Locate`. The optional test below builds a temporary
second library beside the source and verifies all checkpoint pins, scores
and full-text digests, excluding machine-specific timing and heap values.

```sh
BOOK_SOURCE="$src" go test -count=1 -run '^TestCorpus$' -v ./cogito/books/cmd/shelves
```

To export an interactive comparison of the saved results, run the following
from the Memoria root. Open the output locally. It contains aggregate
measurements and requires no corpus or network.

```sh
go run ./cogito/books/cmd/report > /tmp/book-memory.html
```
