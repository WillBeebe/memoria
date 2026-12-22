# Candidate links between notes

Give the index one authorized set of [catalog notes](../catalog/README.md).
Every edge proposes a shared expression between two different notes.
An expression can be a coincidence, and proximity to a passage carries
no authority to read it. The caller chooses which edges to use and
applies its access rules before indexing and again when serving data.

```go
index, err := links.Build(notes)
if err != nil {
    return nil, err
}
return index.Edges(), nil
```

The returned slice is a private copy. Source IDs appear in ASCII order
with `A < B`. Each pair appears at most once. Results are sorted by
`A` and then `B` regardless of input order. A note can link to several
other notes, including through overlapping phrases.

## How terms compete

The index lowercases Unicode words, treats hyphens as separators, unifies
straight and curly apostrophes and removes a trailing possessive `'s`.
A line break or sentence-ending punctuation clears the phrase window.
Single terms and both ends of a phrase must contain at least two letters
and pass a short English function-word filter. Internal words are retained,
as in *Bank of Silver Bay*. Accents are preserved.

Each one- to four-word expression has a posting list. A note contributes
at most one posting per expression even after repeated mentions.
The posting records whether at least one occurrence capitalized all
eligible words. DF counts distinct notes, regardless of capitalization.
Only expressions with DF from 2 through 16 can produce a candidate.

For a given pair, rank each expression by weight divided by DF. Integer
cross-products avoid rounding. The weights are fixed heuristics.

| Expression in the two notes | Kind | Weight |
| --- | --- | ---: |
| Two to four words, with capitals in both | phrase | 4 |
| Other two- to four-word expression | phrase | 2 |
| Single word with capitals in both | name | 2 |
| Other single word | term | 1 |

Ties prefer more words, then smaller DF, longer UTF-8 byte length and
finally lexical order. Capitalization at a sentence start can produce a
false name. Frequent single words can still form uncommon phrases. There
is no model call, synonym expansion, graph traversal or activation step.

## Work limits

`Build` validates the source batch with `catalog.Validate`. It holds at
most 1,048,576 distinct expression keys. A seventeenth distinct source
retires that expression's posting list. The index compares only pairs
from the remaining posting lists. Overlapping terms count separately
toward the 262,144 comparison cap, before merging duplicate pairs. An
exceeded limit returns `ErrTooManyTerms` or `ErrTooManyPairs` with no
partial index.

Run `go test -race ./engine/links` from the Memoria root.
