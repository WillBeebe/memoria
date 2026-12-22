# Learning a graph from retrieval misses

The Go package `github.com/WillBeebe/memoria/engine/adaptive` manages
one catalog per authorized [engine scope](../README.md). A host can
publish a new version after each batch of independently resolved lookups.
No model weights change. The host controls who may submit corrections.

1. Obtain a partition of the notes, for example from the [organizer](../organize/team.go)
   in a staging scope. Call `adaptive.Start(c, scope, notes, groups, false)`
   on a new scope. The initial reader uses flat lexical search. A separate
   scope started with `true` is the fixed comparison and rejects learning.
2. Open a pinned view with `c.View(scope)` and `adaptive.Open(v, scope)`.
   `r.Inventory()` returns a copy of the groups and the version. Use
   `r.Search(question, allowedIDs, 2)` for the two-slot reader. The
   [Comlink peer](../bridge/testdata/peer.go) accepts this snapshot as
   well as the original catalog format.
3. For practice use the **complete authorized scope** and record each
   question and the ordered IDs actually returned. A trusted resolver
   supplies one source ID or two in anchor-to-target order. Submit
   `adaptive.Learn(ctx, c, scope, version, reviews)` only after all reads
   in the batch finish. It recomputes the retrievals, rejects inconsistent
   feedback and uses a version check to publish atomically. An accepted
   batch advances the version even when the graph stays unchanged.
4. Call `adaptive.Extend(c, scope, version, notes, groups)` with a partition
   of only the *new* IDs. Matching base names merge. The host recomputes
   frequencies, assignments and edges from the enlarged catalog and the
   earlier corrections. Frequencies can demote as well as promote links.
   Earlier pinned readers keep their previous graph.

See the [training command](../lab/adapt/cmd/train/main.go) for the full
loop and the [new intake](../lab/adapt/challenge/cmd/extend/main.go)
for a portable handoff. Always check errors before using returned values.

## What changes

Only missed pairs contribute associations. Missed singles are counted.
An unordered pair contributes once, with its first observed direction
retained for grouping. The stored state contains the notes, original
groups, unique corrections and derived graph. It omits practice questions,
reader guesses and answer keys. Opening a snapshot rederives the graph
and checks canonical bytes. A host must still authenticate its source.

- [Candidate links](../links) use a shared phrase, name or word in 2–16
  notes. A verified pair links directly even without shared words. The
  [Fari rule](policy.fari) enables a class for a new pair once two distinct
  corrected pairs support that class at equal or higher document frequency.
  The fixed control enables names and phrases with frequency at most four.
- The [coordinator](graph.go) counts recurring words separately in anchor
  and target notes. It requires two distinct sources on the stronger side,
  ignores ubiquitous words and breaks ties deterministically. Other
  matching notes can join the resulting entry or reference room.
- The [reader](reader.go) keeps the highest lexical match. For slot two,
  it adds a bonus to eligible neighbors proportional to the first match's
  score and inversely proportional to document frequency minus one.
  Phrase, name, word and direct weights are 90, 65, 35 and 100 against
  a lexical weight of 100. A confirmed pair adds 50. A route supported by
  two corrected pairs between different rooms adds 25. Additional slots
  follow lexical order. Failure to identify the first note limits recall.

## Limits

Links cannot expand a grant. Keep unrelated permissions in different
scopes. Room names, document frequencies and links can themselves expose
facts within a scope. Snapshots are plaintext. This is a bounded in-memory
index with rebuilds on publication and open. It makes no constant-time
claim. The [catalog limits](../catalog/README.md) and 16 MiB encoded
size cap also apply to the derived graph. The index caps distinct terms
at 1,048,576 and posting pairs at 262,144. At most 65,536 unique
corrections fit before the count limit. Text and graph size can bind
earlier. The grouping heuristic uses English words. The [study](../lab/adapt/README.md)
found a retrieval gain over flat search and no clear benefit over fixed
links. Room movements alone are insufficient evidence of improvement.
