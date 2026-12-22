# Can a fresh Cogito benefit from another reader’s misses?

**Yes for retrieval against flat search. Fixed links did as well or better.**
The learned graph helped a fresh Qwen3 4B reader give more exact answers
on questions spanning two rooms. No condition produced an exact two-note
answer with both required citations, the primary measure. The evidence
supports following links. It gives no reason yet to prefer learned room
assignments over a fixed graph.

## Four feedback waves

Four independent writer calls and one coordinator call organized each
batch of 42 [fictional notes](data/README.md). Combining identical names
left 162 rooms for 168 notes. Each of four practice waves contained 14
questions. The trusted host supplied the ordered IDs of required notes
after each wave. The [Go coordinator](../../adaptive/README.md) learned
only from incomplete retrievals. A [Fari decision](../../adaptive/policy.fari)
controls when a corrected association can generalize. No language model
weights changed.

After freezing all four revisions, we evaluated each one on every panel.
The chronological score uses revision 1 on panel 1, revision 2 on panel
2 and so on. This reconstructs a periodic check without feeding evaluations
back to the coordinator. Each panel has eight two-note questions, three
direct ones and two with no answer. The 80 practice sources and 88 probe
sources are disjoint. All were searchable from the start.

| Wording and metric | Flat | Fixed links | Learned after each wave |
| --- | ---: | ---: | ---: |
| [Original](results.json) · both notes found | 28/32 | 32/32 | 31/32 |
| Exact answer to a two-note question | 7/32 | 9/32 | 9/32 |
| Exact answer with both citations | 0/32 | 0/32 | 0/32 |
| Direct answer | 5/12 | 6/12 | 6/12 |
| [Reworded](paraphrase/results.json) · both notes found | 15/32 | 27/32 | 27/32 |
| Exact answer to a two-note question | 4/32 | 6/32 | 6/32 |
| Exact answer with both citations | 0/32 | 0/32 | 0/32 |
| Direct answer | 2/12 | 3/12 | 3/12 |

All three abstained on all eight unsupported questions in each run.
Of the 32 pairs, 31 began in separate rooms. Restricting to those pairs,
complete retrieval was 27, 31 and 30 in the first run and 15, 26 and 26
in the second, in table order. Median chronological prompt sizes were
180.5 and 182 tokens, including instructions and evidence.

The [original protocol](protocol.md) produced only three practice misses
and no moves. Before grading, we added a [matched repetition](extension.md)
that changed the wording of practice and probes, reducing [literal
overlap](paraphrase/README.md). It repeats the same underlying facts.
Do not pool the results as independent questions.

| Reworded wave | New misses | Room moves | Rooms | Active links | Both notes on fresh panel | Both notes on all four panels |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Initial | – | – | 162 | 0 | – | 15/32 |
| 1 | 8 | 35 | 132 | 118 | 7/8 | 27/32 |
| 2 | 5 | 23 | 118 | 118 | 7/8 | 27/32 |
| 3 | 6 | 11 | 118 | 119 | 8/8 | 27/32 |
| 4 | 2 | 11 | 114 | 119 | 5/8 | 27/32 |

The [snapshots](paraphrase/trained/snapshots.json) count moves from the
preceding learned version. A note may move more than once. **The first
wave accounted for the entire matched gain.** Later reorganization did
not raise the score. In a [retrospective check](../../adaptive/study_test.go),
removing just the bonus for frequently used routes between rooms changed
0 of 608 ordered evidence lists across the three experiments.

The reserved fifth panel used 12 new pairs. Flat, fixed and the last
learned version recovered 11, 12 and 12 pairs in the original wording
and 5, 10 and 10 with paraphrases. Exact answers were 3, 4 and 4, then
2, 3 and 3. For direct answers the graphs fell from flat's 3/4 to 2/4
in both runs. All abstained on four unsupported questions.

## Transfer to entirely new notes

The [separate follow-up](challenge/protocol.md) added 48 independently
authored fictional notes to the reworded final graph and both controls.
We kept all earlier notes searchable and added no corrections. This
tests a new intake under the same rules. Many names were deliberately
distinctive. The result cannot establish general performance on books
or conversation histories.

| [Original reader](challenge/results.json) | Flat | Fixed links | Learned |
| --- | ---: | ---: | ---: |
| Both notes found | 3/20 | 14/20 | 14/20 |
| Exact answer | 3/20 | 9/20 | 9/20 |
| Exact with both citations | 0/20 | 0/20 | 0/20 |
| Direct answer | 4/6 | 4/6 | 4/6 |
| Correct abstention | 6/6 | 5/6 | 5/6 |

All 20 pairs started in different rooms. Eighteen remained separated
after regrouping. On those same 18 questions the learned graph recovered
12 pairs and gave eight exact answers. Flat search recovered three pairs
and gave three exact answers.

For example, the reader had to find how long the dairy aged its all-sheep
cheese. All systems found the note naming **Birch Lantern**. Flat search
then returned a star atlas announcement. Both graphs found the ripening
note. The reader correctly answered **seven weeks**, but cited only that
second note. On an unsupported question about a moth species it supplied
the orchid’s name with both graphs. See the [full observations](challenge/observed/reader.json).

The [second reader](../../model/bridge.go) was asked to name a connecting
phrase before answering. The example, schema, instructions and release
checks changed together. It scored zero exact pairs under all three
conditions and abstained on all unsupported cases. Its instruction to
use bare numbers conflicted with answers requiring units. It named
**Marble Otter** and cited both correct notes, but gave **14** instead
of **14 litres per minute**. We retained the exact-match rule. This
follow-up cannot isolate the effect of requesting a connecting phrase.

## What the reader receives

The trusted Nectere host grants all notes in the study scope. The
[Memoria peer](../../bridge/testdata/peer.go) ranks that same grant in
each mode over [signed Fari on local Comlink](../README.md). A fresh
reader gets the question, at most two notes and identical instructions
within each comparison. It receives no grading key, training transcript,
room names or previous answers. The two readers in the new intake share
each evidence list. The original reader never filled its second citation
in the two main runs. The [release rule](../../model/proof.fari) checks
valid IDs and a literal answer in a cited note. It cannot verify meaning.
The grader additionally checks exact text ignoring case and whitespace,
then compares the cited set against all required IDs. No calls failed.

## Replay offline

From the Memoria checkout with the sibling Nectere checkout available,
run the following. Build dependencies must already be cached. The model
is unnecessary for replay.

```sh
./engine/lab/adapt/verify.sh
go test -v ./engine/adaptive -run TestRecordedRoomBonus
```

The script checks manifests, reconstructs the catalog from 25 recorded
intake calls, rebuilds both Go binaries, repeats 1,072 Comlink lookups,
verifies 1,056 reader requests against recorded responses and compares
the saved snapshots, outputs and grades byte for byte. Prompt hashes
check replay consistency. They do not authenticate an untrusted dataset.
To recreate the interactive report from the same checkout, run

```sh
cd engine/lab/adapt
work=$(mktemp -d)
go run ./cmd/score -details > "$work/original.json"
go run ./cmd/score -paraphrase -details > "$work/second.json"
go run ./cmd/score -challenge -details > "$work/new.json"
go run ./cmd/report -paraphrase "$work/second.json" -challenge "$work/new.json" \
  < "$work/original.json" > "$work/memoria-learning.html"
echo "$work/memoria-learning.html"
```

The optional `-live` flags on setup, extend and ask use the local
[receipt adapter](../internal/receipt) with Ollama at 127.0.0.1 port
18743, Qwen3 4B, temperature zero, seed 17 and a context limit of 8,192.
Use fresh output directories. No model files, personal data or running
daemon configuration are part of the experiment.
