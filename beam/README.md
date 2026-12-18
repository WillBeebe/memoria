# Running associative retrieval

Use Node 22+ and Python 3.11+ from the Memoria root. These commands use recorded Qwen3 logits and require no model, network or credentials.

```sh
make beam
node beam/query.cjs --root 1 --goal upstream
node beam/query.cjs --root 1 --width 3
node beam/query.cjs --root 1 --blank
node beam/query.cjs --root 1 --lanes 4,8,4 --late --fixed
```

Choose a root from 1 through 64, a goal of `upstream` or `downstream`, and a width of 1 through 12. Use `--original` to switch the descriptions, `--fixed` to stop after the first three batches, and `--late` to hold all evidence until then. The CLI uses lane numbers 1 through 8. The internal API uses 0 through 7 and -1 for a missing observation. `--blank` removes all three. Run `make verify` with the Fari compiler for the standalone `build/Twelve.html` replay of all 128 reworded searches.

## Using another index

Import `search`, `candidates` and `support` from [search.cjs](search.cjs). The [experiment adapter](run.cjs) is one example.

```js
const {search,candidates,support}=require('./beam/search.cjs')

async function retrieve(first, fieldScores, readRecord, followReference, observations) {
  const result=await search({
    first,
    rank: key => candidates(fieldScores(key)),
    open: readRecord,
    next: followReference,
    hints: observations,
    width: 12
  })
  return {result, ranked: support(result)}
}
```

- The synchronous `fieldScores` adapter returns three arrays of 16 finite log scores in address order. The best 24 distinct combinations are generated lazily. An alternative `rank` adapter can return its own bounded list of unique `{id,cost}` candidates. IDs are integers from 0 to 4095. Costs are nonpositive log scores in millionths of a natural-log unit. Supply only information available at that step.
- `open(id)` can return a promise. Reads in the same wave launch together, and the planner processes them in rank order. A failed read rejects the whole search. A record supplies its zero-based `lane` and whatever fields the synchronous `next(record)` needs to choose a reference. The example reader uses the recorded 8B link choice. A lane is ignored when its corresponding hint is absent. Tune `accuracy` only when the observation process is known, from 1/8 (uninformative) up to but excluding 1.
- Three initial waves open prefixes of length one, two and three. Each wave keeps at most twelve active paths. Earlier contenders stay in a separate queue. A saved prefix can return for up to three extra waves if its optimistic bound can still tie or beat the best complete path. No remaining evidence or future word can improve a prefix's score. At most 72 record reads occur. This limits simultaneous reads and work without claiming global optimality.
- The output contains the winning `path`, each batch in `waves`, `reads`, all completed `alternatives`, a log-score `margin` over the strongest competitor or remaining upper bound, and `unresolved` if a retained prefix could still tie or beat the selection. The bound excludes children truncated by the ranker. `support(result)` returns relative shares of completed paths only. Never treat them as absolute probabilities of correctness.

## Recollecting model outputs

Use a separate copy. Start with `make beam` to rebuild the index and exact field prompts. Use the [pinned 8B Q8_0 GGUF and llama.cpp build](../docs/handoff.md#reproduce-and-inspect) in an isolated GPU folder. Copy `beam/compile.sh`, `beam/likelihood.cpp` and only the generated `build/beam/fields.in` as `fields.in`. Run `bash beam/compile.sh` and `./likelihood Qwen3-8B-Q8_0.gguf < fields.in > scores.jsonl`. The scorer conditions on the original prompt and scores each full noun plus the end-of-message token in isolated sequences. No answer key enters inference.

Place the resulting log in `beam/results/` in the isolated copy. Run `node beam/run.cjs` to seal retrieval, then `node beam/maps.cjs` to build anonymous maps including the oracle control. Transfer only `build/beam/beam-maps.json` as `beam-maps.json` plus the [existing reader and scripts](../retrieve/README.md). Run `node retrieve/reason.cjs --run --beam` on the GPU. Return `arrows.jsonl` to `beam/results/`. Follow [verify.sh](verify.sh) for local replay. A changed log intentionally fails comparison with the published summary. The [independent Python audit](audit.py) checks the input panel, receipts, path expansions, scores, bounds, final symbols and file digests. See [the report](../docs/twelve.md) for the results and limitations.
