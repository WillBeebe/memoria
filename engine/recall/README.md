# Search a pinned scope

Open a reader from a Memoria view granted one [catalog](../catalog/README.md).
The index includes every note in that scope. The host chooses which
rooms to search and supplies their note IDs. The same reader can compare
selected rooms with the whole scope under identical scoring.

```go
reader, err := recall.Open(view, scope)
if err != nil {
    return nil, err
}
rooms, version := reader.Inventory()
ids := chooseRooms(rooms, version, question)
return reader.Search(question, ids, 2)
```

`chooseRooms` represents host routing. The inventory contains only room
names and note IDs. Its version stays pinned until the host opens a new
view. Search requires at least one ID, each distinct and present in this
catalog. An invalid selection rejects the entire request. A valid
question is nonblank UTF-8 of at most 16 KiB. The limit is 1–16 notes.

## Scoring

Split lowercase text at every character outside Unicode letters and
decimal digits. Keep tokens of at least two code points. Each distinct
token shared by the question and a candidate contributes
`10000 / (1 + df)` using integer division. Here `df` counts notes
containing the token anywhere in the pinned scope. Repetition in a
question or note has no effect. A token in 10,000 or more notes
contributes zero.

Return positive scores in descending order, breaking ties by ascending
note ID. No hits produce an empty slice. A hit is a candidate passage,
and callers still need to check whether it supports their answer.

Room selection restricts results. Indexing and document frequency
still use the entire grant, and searches traverse matching postings
across that grant. Keep information with different permissions in
separate scopes or export a narrower catalog before indexing.

Run `go test -race ./engine/recall` from the Memoria root.
