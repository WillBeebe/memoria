# Learning search terms from independent sources

The [book study](../books/connect/learn/protocol.md) uses this Go package
to learn which words to search for. For example, two passages about
height might both use *feet*. A fresh reader can reuse that association
without receiving either passage in its prompt.

1. Call `Observe` once per source and property. It lowercases words,
   filters common words and the redaction marker, and keeps distinct
   passage terms. A writer's suggested word counts only if it survived
   those checks. The caller is responsible for authenticating the source.
2. Pool the records with `Fit`. Each full property and its eligible words
   get separate counts. A repeated source for any one key rejects the
   batch, including overlapping phrases such as *tree height* and
   *bridge height*. A term needs at least two sources and a strict
   majority. A single writer can supply both sources. Set `useAdvice`
   to add two points per verified nomination to the source count.
   A tie for first leaves the key out of the vocabulary.
3. Call `Lookup` on the resulting vocabulary. It prefers the full phrase,
   then the word with the highest supporting fraction, then the highest
   score. Remaining ties use the first word in the query. If nothing
   matches, the caller can keep the original query.

A match describes how often a word appeared. The reader still needs to
retrieve and check the evidence for the requested fact.

Run `go test -race -short ./cogito/association` from the Memoria root.
