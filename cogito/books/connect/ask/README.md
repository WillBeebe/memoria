# Can Cogito ask Memoria on its own?

The [next experiment](../learn/README.md) uses these resolved comparisons for practice. Five writers learn a shared vocabulary, then a fresh planner tries 30 questions on different books.

**The shortest input that tied for best on the final 12 comparisons was
the question alone.** Qwen3 4B used a median of 29 input tokens including
the chat wrapper. It generated a plan, then Memoria searched and Fari
selected the answer. The median combined length was 77.5 tokens and the
longest call used 88. No book text entered the model. Seven answers were
complete and five also used all the marked passages. Four were wrong and
one was withheld. The 90% target would require eleven complete answers.

The distinction between a small prompt and a small system matters. The
decoder constrained the response to a fixed tool format. A hand-written
vocabulary compiled the requested properties into search terms. The
[ranker](../shelf/search.go) scanned the numeric indexes over 10,000
books, inspecting up to 31 words around each candidate. That work grows
with the archive. Neither schema nor search cost is part of the prompt
token count. We measured tokens used within a 1,024-token window. We
did not reduce the configured window or establish a universal minimum.

## One call, two books

The user message was “Who was born first, Pierre Augereau or Sir John
Sinclair?” The planner received no history or additional instructions.
Its actual reply used 45 tokens after a 26-token prompt.

```json
{
  "entities": ["Pierre Augereau", "Sir John Sinclair"],
  "property": "birth_date",
  "select": "earliest"
}
```

The [property compiler](planner/aliases.go) translated the request into
`Pierre Augereau year born` and `Sir John Sinclair year born`. The
archive returned 1757 from book 2845, word 52448, and 1754 from book
3304, word 118980. [Fari](exact/policy.fari) selected B. The host returned
**Sir John Sinclair, 1754** with both observations. Numeric names come
from the plan. The integers and excerpts come from Memoria. The model
never sees or rewrites the retrieved evidence.

## Final comparison

The [last panel](validation.json) has eight pairs and four triples
drawn from 28 volumes absent from all earlier panels. It balances min
and max within each size. We froze the [prompt and lookup vocabulary](validation-policy.sha256)
before examining this panel. The detailed instruction was the planned
comparison. The question-only and shorter instruction were measured
alongside it. Every pair of columns below uses **the same model replies**.

| User message | Input | Generated | Combined | Original searches | With aliases | With aliases and all marked locations |
|---|---:|---:|---:|---:|---:|---:|
| Question | 29 | 47.5 | 77.5 | 2/12 | 7/12 | 5/12 |
| Hint and question | 46 | 41 | 86 | 2/12 | 7/12 | 5/12 |
| Detailed instruction and question | 93 | 41.5 | 134.5 | 5/12 | 7/12 | 5/12 |

Input, generated and combined are separate medians. A complete answer
requires the operation, number of searches, all values in order and
winning slot. A location match additionally needs the precise book and
word position for each reference. A correct number from a different
passage may be legitimate or coincidental. The books can disagree,
and we are measuring their reported values. See [original results](validation-results.json)
and [paired results](alias-validation-results.json).

With the question alone, 11/12 plans had the right operation and number
of searches. That still permits bad subject boundaries and wrong terms.
For example, the Florida query returned 100 instead of the reference
59,268 square miles. Fari correctly compared the integers it received
and selected the wrong state. The seven successes were not identical
across prompt lengths. In the shortest run, cycling queries among other
plans of equal arity gave 0/12 correct. Removing each operand in turn
from otherwise answered comparisons produced 25 abstentions in 25 trials.
These controls test dependence on the terms and handling of missing
values. They do not detect a plausible wrong value.

## What led to this design?

The [protocol](protocol.md) records the sequence of tests. The 36 earlier
comparisons and [12 new cases](holdout.json) informed development of
the second interface. The new cases used 28 previously unused books.
The final panel above was separate. All cases were deliberately written
from the library, so they are a small, selected sample.

| Search method | Model | Earlier 36 | New 12 |
|---|---|---:|---:|
| Handwritten search clues, model chooses operation | 4B | 30 | — |
| Free-form queries, question only | 4B | 1 | 0 |
| Free-form queries, shortest best earlier prompt | 4B | 5 | 1 |
| Free-form queries, shortest best earlier prompt | 30B-A3B | 7 | 2 |
| Shared property, detailed instructions | 4B | 13 | 7 |
| Shared property, detailed instructions | 30B-A3B | 12 | 5 |
| Shared property and aliases, question only | 4B | 18 | 6 |
| Shared property and aliases, detailed instructions | 4B | 16 | 9 |

* The initial [4B](results.json) and [30B-A3B](large-results.json)
  runs asked for separate search strings and a single operation. Some
  requests guessed dates or confused “born first” with “birthplace”.
  Standalone digits in search terms contribute no lexical score.
  The [assisted control](../controls.json) used separate written clues,
  with its 60 median input tokens covering only operation selection.
* Asking for subjects, a shared property and a selection improved
  planning on both [4B](fields-results.json) and [30B-A3B](large-fields-results.json).
  For numeric requests the compiler repeats that property per entity
  and adds “year” for date selections. The planner decides how many
  entities to supply. The code never consults the question to fill them.
* The [alias follow-up](alias-fields-results.json) reuses 4B replies
  without new model calls. It converts underscores to spaces, maps
  terms such as birth to born, and supplies likely units such as feet
  for height when omitted. These English-language defaults are search
  preferences and can be wrong. No conversion or unit validation occurs.
  Only the 4B model was tested with these aliases and on final validation.
* On the existing eight authorship questions the question-only 4B run
  with aliases retrieved the correct surname and exact city or work on
  **5/8**, with all five book pairs correct. A short hint gave 6/8.
  This uses the five writers' [32 selected excerpts](../cards/room.json).
  The compiler joins identifying fragments for one lookup. Fari requires
  a single matching surname of the opposite relationship. A name can
  still refer to two different people. These cases are exploratory.

## Reproduce

From the Memoria root with Go 1.27 or newer, replay saved responses and
produce the self-contained interactive report. Neither requires a GPU.

```sh
cd cogito/books/connect
./ask/verify.sh
go run ./ask/cmd/report > /tmp/ask-memoria.html
```

To repeat all searches, supply the pinned [archive and five numeric
partitions](README.md). If needed, create the numeric directory with
`go run ./cmd/collect -library "$lib" -out "$index" | cmp - manifest.json`
using a new path for the index.

```sh
lib=../../../../.book-memory
index=../../../../.book-links
./ask/verify.sh "$lib" "$index"
go -C ../../../../fari/wire run ./cmd/faric go -package policy ../../memoria/cogito/books/connect/ask/exact/policy.fari |
    cmp - ask/exact/internal/policy/policy_gen.go
```

### Ask one question locally

Use the installed qwen3:4b in a local Ollama instance. Run the server in
a separate terminal. The collector uses only loopback on port 18742.

```sh
OLLAMA_HOST=127.0.0.1:18742 OLLAMA_NO_CLOUD=1 OLLAMA_NUM_PARALLEL=1 ollama serve
```

From the connect directory with the library paths above, run the planner
and executor. Inspect the sources before relying on the result.

```sh
go run ./ask/cmd/plan -fields -budget fields \
    -question 'Who was born first, Pierre Augereau or Sir John Sinclair?' |
    go run ./ask/cmd/route -aliases -answer -library "$lib" -index "$index"
```

The first command emits a prompt hash, response and token counts.
The second loads the index and returns the selected subject, decision
and excerpts. Supported questions compare two or three positive integer
observations or join one author to a place or work. This is a study
interface with no general-purpose question classifier.

### Collect fresh plans

For the primary study, run both commands from the connect directory.
Use `-large` for the larger model or `-fields` for the second interface.
The last panel uses only `-fields` with `-validation` on the questions
command. Use new output files for each batch.

```sh
go run ./ask/cmd/questions | go run ./ask/cmd/plan > /tmp/earlier.jsonl
go run ./ask/cmd/questions -new | go run ./ask/cmd/plan > /tmp/new.jsonl
cat /tmp/earlier.jsonl /tmp/new.jsonl |
    go run ./ask/cmd/route -library "$lib" -index "$index" > /tmp/routes.json
```

The study contains 820 planner responses plus paired searches on reused
plans. One local Ollama 0.40.4 instance served fresh, one-message calls
on an RTX 3090. Qwen3 4B and Qwen3 30B-A3B used Q4_K_M weights, seed 17,
zero temperature and a 160-token generation cap. Invalid replies count
as misses. The [collector](cmd/plan/main.go) requests a model tag.
Compare the installed layer digest with the report before a new run.
Token counts are the server's prompt and evaluation counts with the
[existing wrapper](../trial/trial.go). Decoder constraints are shared
across all questions in each interface. There is no question-specific
menu of search terms. Model training and writer time are excluded.
