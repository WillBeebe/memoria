# A second wording for the same memory questions

The [practice](practice.json) and [probe](probes.json) files line up with
the [original panel](../data/README.md) by batch and position. Every
question has new wording. All 128 answers and ordered evidence lists,
including the 12 cases with no supporting evidence, are unchanged.
Use the original 168 notes and the original practice and evaluation split.

The author of the original panel wrote both sets before seeing any
model responses, feedback traces or evaluation scores. The revision
preserves the clues identifying each first note while changing how the
question asks for the fact in the second. For example, a seating question
can ask for the maximum audience size. The hidden entity still has to be
found in the first note.

As a descriptive check, count distinct words of four or more letters
or digits in each two-note question that also occur in its second note
and are absent from its first. Lowercase the text and split on punctuation
and whitespace. Add the counts across each set of questions.

| Set | Joins | Original matches | Alternate matches |
| --- | ---: | ---: | ---: |
| Practice | 48 | 82 | 23 |
| Probes including transfer | 44 | 90 | 34 |

This is a paired wording test. The same author, same facts and repeated
themes limit what it can establish about different authors or new domains.
The word counts describe one surface change. They cannot establish which
questions were harder. Some wording changes also affect the first clue.

Run `go test -v ./engine/lab/adapt/paraphrase` from the Memoria root
to verify the digests, alignment, novel wordings, absence of answer text
and presence of a hidden link between sources, and to reproduce the counts.
