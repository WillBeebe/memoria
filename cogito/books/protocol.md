# One shelf, then a library

Use prefixes of 1, 1,000 and 10,000 distinct source texts in acquisition order.
Keep every byte, even front matter. Use one growing writer and publish an
immutable checkpoint at each size. Compare the live index to a separate
process opening each checkpoint without access through its interface to the
corpus or to the expected answers. No probe can change either index.

* Store the exact texts once in an append-only collection. Preserve a
  digest per 4 KiB page. The route to a known page should require one page
  read, regardless of the number of books. Check one location per book,
  including the first book again as the collection grows. Independently
  verify the complete reconstructed texts after the final checkpoint.
* Learn a sparse phrase index from the text. Save the first four words
  of every 32-word group as a fingerprint and a pointer. For each book,
  choose a deterministic interior location independent of index hits.
  Probe with eight and 36 consecutive words without a title or address.
  Check the book, byte position and next 128 bytes. Try a damaged cue
  as well. Bound candidate work, verify source bytes, count wrong returns
  separately from abstentions and retain failures. Repeated passages can
  defeat identification. This is exact quotation matching.
* Time warm page access separately from excerpt search, incremental ingestion
  and startup. Report checkpoint sizes including the index. The OS page
  cache is shared. A fresh process need not imply a cold disk.
* In a separate native count room learn twelve next-word length classes
  from the first three quarters of each text. Reserve the end for probes.
  Give the count reader only the pinned snapshot and histories. Compare
  held-out log loss with pooled frequency and uniform baselines. The exact
  archive and the score key are outside its inputs.

These are specialized deterministic readers. This protocol tests external
storage, addressability, excerpt recognition and a small prediction task.
It makes no claim about answering arbitrary questions across all books.

## Follow-up after seeing the first results

The 36-word panel at 10,000 books abstained on 2,082 probes. Keep the
same frozen library. Try 100 words on the same starts and again at new
positions from seed 83297 instead of 35831. Compare a plain 100-word search
with the following change. A whole-word match must align with one of 32
offsets relative to the index. For each possible offset use the rarest of
the four-word fingerprints available at that spacing. Check up to 64
candidate locations as before. Record extra index work separately. Score
position and 128 following bytes at the new boundary. All positions come
from the same corpus. This is a follow-up, not an independent corpus.

A long cue in record 2393 exceeded the input budget. Keep the 2,048-byte
limit. Count unavailable long cues as abstentions for both 100-word methods
and include them in the denominator.
