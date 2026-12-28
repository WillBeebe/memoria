# Which book questions should Memoria answer?

A fresh Qwen3 4B planner saw each question once. The median input was
**31 tokens** including the wrapper, with zero passages in the prompt.
Memoria found the evidence and Fari compared the numbers. On 30
questions from 70 held-out books, the learned rule released 11 answers.
**Ten were complete**, and nine of those matched every annotated location.
The price of 10/11 precision was 11/30 coverage.

## What each part contributed

All six conditions used the same [recorded plans](plans.jsonl).
A complete answer needs the right operation, number of subjects, every
integer in question order and the right winning slot. The last column
counts complete answers where every selected book and word offset also
match the annotated sources. A book can repeat a fact elsewhere.

| Search method | Complete | Wrong | Withheld | All locations |
| --- | ---: | ---: | ---: | ---: |
| Original properties | 6 | 19 | 5 | 4 |
| Earlier manual translations | 14 | 11 | 5 | 12 |
| Writer 0 and its 23 passages | 11 | 12 | 7 | 8 |
| Repeated words in all 136 passages | 15 | 12 | 3 | 13 |
| Repeated words plus five writers' suggestions | 15 | 12 | 3 | 13 |
| Same five writers with learned trust | 10 | 1 | 19 | 9 |

The rule withheld 11 errors and five complete answers in addition to
three already missing or tied. Replacing each best hit with the strongest
rival carrying a different integer yielded zero complete answers.
See the [scores](results.json) and [search results](routes.json).

**Did the model writers help?** They added eight vocabulary keys to
the 53 learned from repetition alone. They changed the searches and the
returned integers for one question about area, from searching for *miles*
to *square*. Both attempts failed. Writer 0 saw fewer passages, so its
result cannot isolate worker count. In a further check after scoring,
we also refit trust with writer suggestions removed. It selected the
same rule and released exactly the same answers. That check needed
[three additional practice searches](extra-routes.json). Run
[TestPassageOnlyCalibration](study/replay_test.go) to reproduce it.
The question planner still ran in every condition.

**What slipped through?** Question 23 compared two distances. The
planner listed Lockwood's Folly, Wilmington and Silam as three subjects,
omitting Sandakan. Two searches found the same 23-mile passage. The
third found 175 miles. Strong matches gave this malformed comparison a
12% margin. A check of the planned subjects and relationships deserves
a separate trial on new questions. We left this error in the score.

## From empty vocabulary to a fresh reader

1. **Practice.** Reuse the [previous study](../ask/README.md), including
   its former validation cases, as 60 resolved training questions.
   The five writers get 23, 32, 29, 24 and 28 separate source books by
   book number modulo five. Each receives a property from an earlier
   question-only plan and a short verified passage with its target
   integer replaced by `[number]`. These curated pairs supply supervision.
   Each writer proposes one word. The five streams share frozen model
   weights and use separate calls without chat history.
2. **Learn.** The Go [coordinator](../../../../engine/README.md) gives
   each worker its own input. Of [136 proposals](writers.jsonl), 91
   were usable literal words. The [association learner](../../../association/README.md)
   counts distinct books for each normalized property and its words.
   It needs a strict majority and at least two sources. A literal vote
   adds two points to a word's rank. Ties leave the key empty.
   Six books across five writers supported *birth date → born* through
   repetition alone. Three supported *population → inhabitants* with
   three votes. The 61 keys also include accidents such as *later → opened*.
   There is no hand-written translation list in this training step.
3. **Calibrate.** Leave out one fifth of the questions at a time when
   fitting the vocabulary. Predict each omitted question using the other
   folds. For retrieval, permit only books 1–3,500 plus the earlier
   references, 3,571 volumes in total. Compare five signals on the 60
   resolved predictions. [Trust fitting](../../../reliability/README.md)
   rewards a complete answer by one, penalizes an error by two and allows
   abstention. The chosen rule accepted 13 practice predictions, 12 right.
   These are calibration figures. Refit vocabulary on all practice cases,
   then freeze the [history](training.json) and [snapshot](books.memoria)
   under the [recorded digests](frozen.sha256).
4. **Read.** A separate reader opens the frozen state and the existing
   [10,000-book archive](../../README.md). The 30 new comparisons use
   20 pairs and 10 triples from 70 distinct books outside calibration.
   Each comparison crosses writer partitions. These books were held
   out of this experiment's learning. The model's pretraining exposure
   is unknown. The question-only call uses the original constrained
   [fields schema](../ask/planner/fields.go). Median generation was
   48 tokens and median combined use was 78.5 of 1,024 configured tokens.
   The schema, archive and search work are external to that count.
   The vocabulary matched 29 questions. Search still scans indexed
   candidates and retains the earlier date and unit preferences.
5. **Decide.** [Fari](../ask/exact) selects the winner from the retrieved
   integers. Missing inputs or a tied winner block an answer. The learned
   [Fari rule](../../../reliability/policy.fari) requires nonzero coverage
   and at least a 10% lead for each fact over the best different integer,
   relative to the top score. A missing rival scores zero. The margin is
   a ranking signal, never a probability. The grader compares decisions
   with [test labels](test.json) and [reference locations](support.json)
   after retrieval. See the [original protocol](protocol.md).

## Hand off a reader

The 4,885-byte [reader snapshot](reader.memoria) contains only
`books/vocabulary` and `books/trust`. The larger study snapshot also
contains the two diagnostic vocabularies. The library and index are
separate. An embedding host controls grants, publication and identity.
The worker sees a pinned view, and a caller can export just that view.
This is an in-process Go prototype for cooperating code. The snapshots
are plaintext. The experiment makes no change to live Nectere routing.

A Go host can pass the planner's JSON reply to [Reader.Ask](reader.go).
The callback sees the search terms and chooses which library to query.
Withheld results contain no proposed answer, subject or evidence.

```go
reader, err := learn.Open(view)
if err != nil {
    return learn.Answer{Withheld: true}, err
}
return reader.Ask(reply, func(batch learn.Batch) (learn.Routes, error) {
    return batch.Search(library, index)
})
```

From `memoria/cogito/books/connect`, use the paths to the existing
pinned archive and numeric partitions. The saved eighth plan compares
Thomas Mann, Eliza Leslie and Samuel Lover. The fresh reader selects
Eliza Leslie, 1787, and gives all three passages.

```sh
lib=../../../../.book-memory
index=../../../../.book-links
sed -n '8p' learn/plans.jsonl |
    go run ./learn/cmd/route -answer -snapshot learn/reader.memoria -library "$lib" -index "$index"
```

For a new question use the [local model setup](../ask/README.md).
Only model collection needs a running inference host. The Go collectors
use local Qwen3 4B on port 18742 with temperature 0, seed 17 and a 160
token output cap. Keep new outputs separate from the sealed run.

```sh
go run ./ask/cmd/plan -fields -budget fields \
    -question 'Which writer was born first, Thomas Mann, Eliza Leslie, or Samuel Lover?' |
    go run ./learn/cmd/route -answer -snapshot learn/reader.memoria -library "$lib" -index "$index"
go run ./learn/cmd/teach > /tmp/new-writers.jsonl
go run ./learn/cmd/questions | go run ./ask/cmd/plan -fields -budget fields > /tmp/new-plans.jsonl
```

## Replay locally

The Go and Fari replay uses archived responses. The optional HTML view
presents the scored records offline. The larger verification also repeats
the restricted and full-library searches and verifies all 206 references.

```sh
./learn/verify.sh
go run ./learn/cmd/score -details
go run ./learn/cmd/report > /tmp/learn-memoria.html
./learn/verify.sh "$lib" "$index"
```
