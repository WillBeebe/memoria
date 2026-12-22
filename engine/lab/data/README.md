# Mixed memory panel

Give the organizer [the notes](notes.json) alone. Each record has an
opaque ID and its text. The 54 records are interleaved by hand. A writer
may discover categories that differ from the sources below. The labels
here are for auditing the experiment and have no role in access control.

* **18 book excerpts** come from 18 distinct volumes in the earlier
  [PG-19 comparison set](../../../cogito/books/connect/learn/test.json).
  The excerpts preserve the words and numbers, with light changes in
  punctuation, capitalization and emphasis. Some are fragments.
  [The Go test](data_test.go) maps each note to its book number and
  compares normalized text. See the [archive selection](../../../cogito/books/corpus/README.md)
  for the edition and limitations. These are historical statements in
  that edition. The test asks what the excerpts report.
* **17 project observations** describe invented rehearsals, shoots,
  equipment failures, recording sessions and timed trials.
* **19 conversations** feature three fictional speakers. Fred appears
  seven times, Mira and Jon six times each. All exchanges were written
  for this exercise. No personal messages or project logs were used.

Names overlap on purpose. A geographic name can recur on a camera rig
or recording session. The same device can appear in a repair report and
a conversation about borrowing it.

## Evaluation

The [36 questions](questions.json) were written independently of the
organizer, ranker and model outputs. Keep the answer and source list out
of the reader. An answer is a short literal copied from one of the
required notes. A comparison or linked lookup needs both sources even
though only one contains the returned text.

| Question type | Count |
| --- | ---: |
| One record | 20 |
| Compare two records from the same source type | 5 |
| Link a conversation to a book or project observation | 5 |
| No supporting answer in the panel | 6 |

The six unsupported questions have empty answers and empty source lists.
They ask for plausible missing details. An answer known from outside
the panel still lacks support here. Reused book passages may be familiar
to the model. Some questions share evidence, so the 36 scores describe
a small hand-built panel with correlated cases.

Run `go test ./engine/lab/data` from the Memoria root to verify the
excerpts, unique IDs, case counts, references and literal answer checks.
