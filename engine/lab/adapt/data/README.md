# A fictional collection for learning from misses

These notes and questions were written for this trial without reading any
model outputs. All people, works, projects, venues and events in this
collection are fictional. No personal conversations were used. Some place
names are real. No passages or question labels from the earlier 54-note
trial are included.

The organizer starts with [168 notes](notes.json). Each has a randomly
assigned opaque ID and plain text. Note order is shuffled independently
of ID assignment. The same speakers appear in several settings. Many facts
involve similar attributes, such as a venue’s capacity, a technical repair
or a publication date. There are no prescribed room assignments.

| File | Batches | Two notes per batch | One note per batch | Unsupported per batch | Distinct notes across batches |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Practice](practice.json) | 4 | 12 | 2 | 0 | 80 |
| [Periodic probes](probes.json) | First 4 | 8 | 3 | 2 | 64 |
| [Transfer](probes.json) | Last 1 | 12 | 4 | 4 | 24 |

For each two-note question, the first source identifies an entity from a
description, and the second supplies a fact about it. The full name that
connects the two notes is omitted from the question. The expected answer
is a short literal from the second note. Each single-note question asks
for a separate detail. An unsupported question has an empty answer and an
empty source list. Questions are shuffled within each batch.

## Separation and limitations

- All 128 questions differ. So do all 116 nonempty answers after
  normalizing case, punctuation and whitespace. No supporting note occurs
  in two batches. Within a practice batch, some entity records support
  two questions about different facts, reached through different first
  notes. Singles also share notes with joins within a batch.
- The held-out facts are present in the original catalog. Only practice
  questions, misses and their verified sources are eligible for feedback.
  These probes test new questions about stored information. They do not
  test adding previously unseen notes at inference time.
- The fictional questions share themes, several speakers and some phrasing.
  A good result on this small, deliberately linked panel needs confirmation
  on independently sourced text. Source count alone says nothing about
  whether a pair spans two learned rooms. Measure that separately against
  a specified version of the graph.
- The [Go test](data_test.go) pins all three files and checks case counts,
  source isolation, literal answer support and a shared phrase or rare
  word outside the question for each join. A lexical overlap check cannot
  establish that the model reasoned from both facts.

From the Memoria checkout run `go test ./engine/lab/adapt/data`.
