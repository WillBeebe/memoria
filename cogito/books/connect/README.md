# How little context can a fresh reader use?

**Seven words per book** was the smallest tested budget tied for the best
direct result when searching 10,000 books. The reader got every number and
the comparison right on 17 of 24 questions. Thirteen also used every marked
location. **No budget reached the planned 22 of 24.** A separate test with
five model writers found that the stored records sometimes gave a better
answer than the reader returned.

See the [protocol](protocol.md), [cases](cases/) and [scores](results.json).
The offline report below lets you change the budget, compare search methods
and inspect the actual user message and reply.

## Can the reader choose the searches?

The [question-only follow-up](ask/README.md) removes the hand-written
clues. It compares two planners and tests whether Fari can return the
answer directly. On 12 final comparisons the shortest prompt tied both
longer prompts at seven complete answers once the search translated
property names into words used by the books.

## Two kinds of writers

* Five **Go writers** each got 2,000 books from the [pinned PG-19 library](../README.md).
  The collector streamed each book to the process assigned by book ID
  modulo five. Before seeing any question, these processes independently
  indexed 5,444,323 whitespace words containing a decimal digit. Their
  [five files](manifest.json) total 21,857,292 bytes. The book text remains
  in the archive. This numeric index extends that archive separately from
  Memoria's predictive counters.
* Five **model writers** each got five to seven previously selected excerpts
  from different books. They used the same local Qwen3 4B weights in separate
  processes, one fresh request per excerpt, without questions, groupings
  or candidate labels. Another process read the combined [records](cards/room.json).
  The exercise tests transferring facts with a fixed schema. Only these
  32 excerpts went through model extraction.

A fresh reader shared no conversation history with a writer or a previous
question. One warm, frozen model served all calls. Its weights and prior
knowledge stayed the same. None of the evaluations trained a model or
wrote predictions to the book store.

## Comparing numbers across two or three books

The 24 questions cover 56 different books. Sixteen require two sources
and eight require three. Every required source for a question belongs
to a different writer. The referee verifies the unique passages against
the archive. Their numbers are claims made by the books.

For example, who was born first, Pierre Augereau or Sir John Sinclair?
The reference values are 1757 from book 2845 and 1754 from book 3304.
A joint answer requires **both values and Sinclair**. The strict column
also requires the search to center each excerpt at the marked word in
the marked book. This excludes alternative passages that might be valid.

| Words per source | Median evidence words | Median prompt tokens | Correct choice | Joint | Joint at all marked locations |
|---:|---:|---:|---:|---:|---:|
| 1 | 2 | 76 | 12 | 11 | 11 |
| 3 | 6 | 83 | 15 | 13 | 12 |
| 7 | 14 | 96.5 | 18 | 17 | 13 |
| 15 | 30 | 122 | 18 | 17 | 12 |
| 31 | 62 | 174.5 | 13 | 10 | 6 |

At seven words per source the two-book questions yielded 13/16 complete
answers and 12/16 with both locations. Three-book questions yielded 4/8
and only 1/8 with all locations. In that last case, 21 evidence words
and 105 model input tokens were enough to select Moscow (1755) ahead
of Bonn (1818) and Corfu (1824). The groups cover different subjects,
so the gap cannot be attributed to book count alone.

The search received **a separately written clue per fact**. Clues often
share words with the passage. Decomposing arbitrary questions remains
untested. The [ranker](shelf/search.go) scans the five indexes in a batch,
examining up to 31 words around each number. It favors close matches to
longer words. The global competition ignores the book ID. A separate
control uses it to restrict the search. These found 44 and 47 of 56
marked locations respectively. Only the chosen excerpts, main question,
labels and instructions reach the model. One word typically gives away
the selected number. Finding it can require substantial work.

The numbers above bound **model input**. Search work grows with the
archive. This study establishes neither constant-time question answering
nor a universal minimum context. A direct page read at a known address
is a different operation. The cases were written from this collection,
with small samples and no random population sampling.

### What if the evidence changes?

* The question alone yielded 10 correct choices and zero complete answers.
  With the marked passages the reader got 20 complete answers. One number
  at each marked position gave 19. After swapping two values and changing
  the key accordingly it got 17.
* Removing one marked passage at a time left zero complete answers.
  Qwen3 abstained just 7 times in 56. The [missing writer experiment](controls.json)
  instead removed that writer from every search slot without a marker.
  Seven-word excerpts from the remaining writers produced 20 correct
  choices, 2 complete answers and 12 abstentions in 56 trials. Neither
  complete answer could have used all the marked sources.
* The [unit follow-up](follow.json) favored plausible years and nearby
  measurement units. On 12 new questions from 24 other books, giving
  the reader one number per book produced 9 complete answers instead
  of 7, at 73 median prompt tokens. Eight matched all marked locations.
  Individual location matches fell from 21 to 20 of 24.
* In a different design the model chose only min or max. The host fed
  one integer at a time to a [Fari comparison](policy.fari), keeping the
  leader, its slot and a tie flag. The [reducer](trial/reduce.go) refuses
  missing inputs and ties for first. This check cannot catch a present
  but wrong number. The initial model chose min 36 times. Defining both
  operations explicitly yielded 36 correct operations, 30 complete
  answers and 28 with all locations correct. That **exploratory rerun**
  used 60 median prompt tokens plus two or three separately retrieved
  numbers. It reused all 36 cases after inspection.

## Joining a title to a birthplace

One book credits *Penrod and Sam* to Booth Tarkington. Another reports
his birth in Indianapolis. The [eight questions](cases/bridges.json)
ask for a title from a birth description or a birthplace from a title.
For example, the compact records supplied to the reader in the first
case were `tarkington` and `tarkington Indianapolis`.

### Five writers and a new reader

The first writers labeled every excerpt as a work and formed no pairs.
Some titles they supplied were absent from the text. In an exploratory
second pass the host used the literal phrase “was born” to request a
place, otherwise a title. It checked whether the person and value each
appeared as consecutive words after normalization. This passed 31 of 32
records. The check alone cannot verify an attribution. Both runs are saved.

[Search](shelf/cards.go) received the original question without extra
clues. It matched the most relevant excerpt by shared words, then either
offered the reader every verified record of the opposite type or followed
the surname in software. A tied starting match or an ambiguous or missing
surname link blocks the compact lookup. A surname alone is a weak identity
key outside this sample.

| Input to fresh reader | Calls | Median words of evidence when called | Median prompt tokens when called | Exact surname and answer |
|---|---:|---:|---:|---:|
| Question alone | 8 | 0 | 56.5 | 0/8 |
| Surname and all opposite records | 8 | 61.5 | 193 | 1/8 |
| Surname and matching record | 7 | 3 | 67 | 1/8 |

The [compact lookup](cards/results.json) found the intended books on
7 of 8 questions. Returning the stored surname and value directly would
have matched **6 of 8**. One stored title included a date range and
one search favored “Massachusetts” over “Beverly” and “1826” because
the desired book abbreviates the state. A fresh model often returned
the surname again as the answer. Three question-only replies reached
the output cap with invalid JSON and count as misses. When either
required writer was removed, the lookup abstained on all 16 trials
before a model call. This is a small, selected set, with one original
miss even with all writers present.

### Separating extraction from reading

A separate assisted version supplied a marked clue and three candidate
passages from four distinct books per question. The initial model returned
letters in both fields and got zero exact answers. After clarifying the
fields on the same cases it got 5/8 with full passages and 6/8 with
manually shortened evidence. Rotating the surname gave 3/8. Removing
the clue or the correct option led to correct abstention on 0/8 and
1/8 respectively. This version requires the letter and the city or
title. It has a different task and output format from the five-writer run.

## Replay

From the Memoria root, use Go 1.27 or later. No model, corpus, browser
service or network is required to regenerate the scores or the HTML.

```sh
cd cogito/books/connect
./verify.sh
go run ./cmd/report > /tmp/cross-book.html
```

Supply the pinned [library directory](../README.md#reproduce-or-use-the-library)
to rebuild five partitions in temporary storage, check all routes and
re-read every reference. The second command below also checks generation
when the Fari checkout is present next to Memoria.

```sh
./verify.sh "$HOME/.memoria-library"
go -C ../../../../fari/wire run ./cmd/faric go -package policy ../../memoria/cogito/books/connect/policy.fari |
    cmp - internal/policy/policy_gen.go
```

### Optional local inference

The saved run used Ollama 0.40.4, qwen3:4b Q4_K_M, an RTX 3090,
temperature zero, seed 17, a 1,024-token window and a 56-token output
cap. Check the weight layer digest in [results.json](results.json)
before comparing fresh runs. The collector requests the local tag.
The model server may reuse prompt prefixes. Token counts use its
`prompt_eval_count` including the [chat wrapper](trial/trial.go) and
exclude generated tokens, decoder constraints, writer calls and search.
A SHA-256 digest binds each saved reply to the user message. Within
the main numeric panel, 313 distinct messages cover 488 trials.

Start the local server in a separate terminal with the model installed.

```sh
OLLAMA_HOST=127.0.0.1:18741 OLLAMA_NO_CLOUD=1 OLLAMA_NUM_PARALLEL=1 ollama serve
```

Use a temporary copy so a fresh collection never replaces the archived
measurements. From this directory the following commands collect all
panels. Keep the module path available by placing the copy under the
Memoria root as shown.

```sh
lib="$HOME/.memoria-library"
work=$(mktemp -d ../../../.connect.XXXXXXXX)
cp -R . "$work/"
cd "$work"
go run ./cmd/prepare | go run ./cmd/reader > replies.jsonl
go run ./cmd/prepare -follow | go run ./cmd/reader > follow-replies.jsonl
go run ./cmd/controls | go run ./cmd/reader > controls.jsonl
go run ./cmd/bridge -library "$lib" | go run ./cmd/reader > bridge-initial.jsonl
go run ./cmd/bridge -library "$lib" -explicit | go run ./cmd/reader > bridge-explicit.jsonl
./writers.sh first -initial
./writers.sh revised
cp first/*.jsonl cards/initial/
cp revised/*.jsonl cards/
go run ./cmd/cards -publish > cards/room.json
go run ./cmd/cards | go run ./cmd/reader > cards/reader.jsonl
go run ./cmd/score
go run ./cmd/score -follow
go run ./cmd/controls -score
go run ./cmd/cards -score
```
