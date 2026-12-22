# Can Nectere reuse a self-organized Memoria?

Freeze before collecting outputs. Fix notes and queries separately.
Only notes go to organization. The reader receives the question, never
the gold answer or source IDs. Aggregate accuracy after all arms finish.

* Start empty. Add the first 28 shuffled notes, then the remaining 26.
  Split new notes round-robin across four independent Qwen3 4B calls per
  intake. Ask for reusable room names without a list of categories.
  One coordinator call per intake sees the proposals and the whole
  authorized set including previous names. It may rename, merge or split.
  Require one valid name per input. Publish or reject the whole version.
  Freeze the second version before reading questions.
* Use fresh calls with fixed weights, no history, temperature 0, seed 17.
  For each question choose one or two rooms from names alone. A local
  Nectere graph resolves IDs from the supplied catalog. Ask the Memoria
  coordinator over Fari on local Comlink for at most two matching notes.
  Score eligible notes by summing 10000 div (1 + document frequency) over
  distinct matching lowercase letter/digit tokens of length at least two.
  Count frequency across the authorized scope. Break ties by ascending ID
  and discard zero scores.
* Compare routed, flat (all authorized notes), and shuffled (same room
  names and sizes, same choices, seeded shuffle of note IDs). Repeat the
  same answering prompt for each arm, with only the question and up to two
  returned notes. Ask for a short literal answer with supporting IDs or
  abstention. Require a nonempty answer to occur in cited text and all
  citations to be distinct members of the returned evidence. Also try
  answering from the question alone without a memory tool as a separate
  factual-recall baseline. No score-based model selection or retries.
* Report separately the 30 answerable questions, 6 missing-evidence
  questions, single- and double-source results, exact answer after case
  and whitespace normalization, correct answer plus exact source set,
  retrieval coverage, average candidate count and prompt tokens.
  Compare raw model replies and validated replies. Missing evidence is
  measured by abstention. Unsupported cases never count as recalled facts.
  This is one small mixed panel and a single shared model. The two-step
  questions may require an intermediate lookup beyond the two-note budget.

## Additional condition declared after organization and before opening questions

The unbounded coordinator gave every note its own label. Preserve this
version and both original comparisons. Also ask a fresh coordinator to
invent between two and eight broader names using the learned labels.
Assign each leaf to a name with a second model call. Freeze this grouped
catalog, and a second shuffle with its own matched sizes. Use the same
reader and the same budget. Report both layouts regardless of outcome.

## Final organization condition before opening questions

The first bounded assignment put 48 notes into one room. Keep that result.
In a separate test have the coordinator describe general categories from
the original notes and proposals, then assign each note independently to
one of the categories. Use two to eight categories, keep a size-matched
shuffle and test every condition. Stop changing organization after this
pass, even if the grouping fails again.
