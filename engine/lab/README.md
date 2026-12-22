# A fresh Cogito reads rooms organized by other Cogitos

**The local connection worked. Choosing rooms first lost evidence.**
On 30 answerable questions, a fresh Qwen3 4B reader answered 23 correctly
with flat retrieval, 14 with the original learned labels and one with no
memory. Every reader with memory could inspect at most two passages.
All 36 questions used new calls without previous messages.

## Try one signed exchange

Use sibling Memoria and Nectere checkouts with Go 1.26+, the pinned Go
modules cached, and local Unix sockets. Run from the Memoria root.

```sh
./engine/bridge/build.sh
cd engine/lab
go run ./cmd/questions <data/questions.json |
    go run ./cmd/run -bin ../../build/bridge -demo 1
```

“What year was Detroit founded?” selected `detroit-founding-year` and
`katalla-founding`. Two notes were eligible. The reader answered **1701**
and cited **n36**. Try `-demo 6` for a failure. The question about
Fred's favorite writer reached the room for Corfu's population. The
answer was withheld. Use `-mode flat` to let the host search the full
authorized scope. The replay verifies each model input against its
recorded hash. Every inventory and retrieval still uses a real local call.

## What crossed the wire

The [Memoria coordinator](../organize/team.go) publishes one complete
partition at a time. The [peer](../bridge/testdata/peer.go) starts in a
different process from Nectere. It opens a pinned, host-selected scope.
The two processes use private pipes to exchange temporary public
credentials, a local socket address and readiness. They use the existing
Comlink local-only handsets and signed Fari v1 streams for the inventory,
query, evidence, finish and acknowledgement. A call pins both authors and
the vocabulary `nectere/memoria/recall/v1`. No public exchange or existing
phone identity participates.

The Nectere `cogitamus/memread` adapter follows the room and position
edges in its graph. It checks the returned IDs against the request. The
Memoria [reader](../recall/README.md) ranks only eligible evidence.
The [Fari release check](../model/release.fari) requires distinct,
in-scope citations and a literal answer in at least one cited note.
A literal match cannot establish whether the answer uses every fact
needed for the question.

The comparison uses `dag-ctl exp memoria-recall` with one trusted study
scope. The separate Nectere `Supervisor.OpenMemoria` integration limits
rooms per agent and shares a call budget across readers. It rejects flat
requests from those readers. Test this path from the Nectere root after
building the two binaries.

```sh
N_COMMAND_PEER="$PWD/../memoria/build/bridge/memoria-peer" \
N_COMMAND_SNAPSHOT="$PWD/../memoria/engine/lab/frozen/shared.memoria" \
go test -race -short -count=1 -v -run '^TestSupervisorMemoria' ./internal/coordinator
```

This is an opt-in local integration. The running daemon and its routing
defaults are unchanged. The host must trust the binaries and snapshot,
authenticate users and issue grants. Keep private histories in separate
scopes. Room names can themselves contain facts. Snapshots are plaintext.

## How the rooms formed

The [54 shuffled notes](data/README.md) include 18 earlier book excerpts,
17 invented project observations and 19 invented conversations. The
[protocol](protocol.md) and [input digests](panel.sha256) separate
organization and evaluation. The model never sees the answer key. The
weights stay fixed. Four logical writers and one coordinator use the
same local Qwen3 4B instance with separate prompts. No taxonomy is
supplied. The coordinator can see the authorized text, previous names and
writer proposals. A worker can propose labels only. The host keeps
original text and checks the partition before publication.

* **Unrestricted.** The writers split 28 new notes, then 26 more. The
  [coordinator](frozen/history.json) changed only one of 54 proposals
  and retained all 28 earlier labels. Every note ended up in its own
  room. Labels such as `eliza-leslie-birth` function like an index.
* **Batch grouping.** After seeing the one-note rooms and before testing
  questions, we asked for two to eight broader categories. The model
  copied early labels and put 48 records into
  [one of seven occupied rooms](frozen/parents.json).
* **Individual grouping.** We then asked for descriptions as well as
  [category names](frozen/categories.json) and placed each note with
  a separate call. Only four of eight categories were used. Their
  [sizes](frozen/individual.json) were 45, 5, 2 and 2. The largest was
  `technical-setup`. We retained all three layouts and their matched
  shuffles under [frozen digests](frozen.sha256).

## What a fresh reader recovered

The [grader](internal/grade/grade.go) ignores case and differences in
whitespace. All counts except the last two columns below refer to the
30 answerable questions. “All facts” requires retrieving every annotated
source. “Cited” requires an exact answer and the exact set of source IDs.
The final two columns cover the full 36 questions. Candidate count
measures eligible IDs, with no claim about speed. Input counts combine
selection and answering prompts. A shuffled control reuses the exact
room choices and charges the same selection tokens.

| Method | Exact | Cited | All facts | Withheld | Mean candidates | Median input tokens |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| No memory | 1 | 0 | 0 | 1 | 0 | 49 |
| Flat search | 23 | 19 | 25 | 6 | 54 | 130 |
| Unrestricted | 14 | 13 | 14 | 15 | 1.25 | 533.5 |
| Unrestricted, shuffled | 0 | 0 | 0 | 30 | 1.25 | 533 |
| Batch grouping | 0 | 0 | 0 | 30 | 4.36 | 237 |
| Batch, shuffled | 0 | 0 | 0 | 30 | 4.36 | 220 |
| Individual grouping | 4 | 3 | 5 | 26 | 11.75 | 214.5 |
| Individual, shuffled | 2 | 2 | 3 | 26 | 11.75 | 210 |

All seven memory conditions withheld the six unsupported questions.
The unaided model produced nonempty responses to all six. The local
inference server failed during the first unaided pass, which was
interrupted before scoring. We restarted the unchanged prompts with
failure accounting. One HTTP 500 on question 19 was recorded as an
abstention in the no-memory condition and excluded from its token median.
All memory calls completed. The literal check left the exact answer
counts unchanged.

Flat search answered 19/20 single-note and 4/10 two-note questions.
None of the four comparisons cited both required sources. For example,
the reader found the longer-lived battery pack, Birch, and cited only
its own trial. The other battery's result is essential to the comparison.
No condition achieved a fully cited two-note answer. Learn how to ask
for a second fact and verify each operand in a future independent trial.

This small panel includes correlated examples and reused public excerpts.
The study measures written room labels, eligibility, literal answers and
provenance. It does not establish performance on personal histories,
larger archives or arbitrary multi-step reasoning.

## Replay or run a new question

From the Memoria root, the full verification needs both checkouts and
no model service. It reconstructs the four-writer sessions, checks the
frozen snapshots, opens real local calls, verifies 252 lookups and checks
the input hashes and output records for 396 reader calls. The interactive
page contains only the study results and works offline.

```sh
./engine/lab/verify.sh
cd engine/lab
go run ./cmd/score -details | go run ./cmd/report -details - > replay.html
```

For a new question only, use a local Ollama instance with the
`qwen3:4b` model installed. The [collector](internal/receipt/receipt.go)
contacts only loopback on port 18743, with seed 17, temperature zero and
an 8,192-token window. Run the server in a separate terminal.

```sh
OLLAMA_HOST=127.0.0.1:18743 OLLAMA_NO_CLOUD=1 OLLAMA_NUM_PARALLEL=1 ollama serve
```

From `engine/lab`, use `-mode shared` for learned labels or `-mode flat`
for all permitted notes. Never direct the experiment at an unauthorized
scope. The command uses the fixed study snapshot.

```sh
go run ./cmd/run -bin ../../build/bridge -live -mode flat \
    -question 'What year was Detroit founded?'
```

[Recorded results](results.json) · [Reader outputs](observed/reader.json)
· [Prompts and model adapter](../model/model.go) · [Source panel](data/notes.json)
