# Do corrections improve cross-room recall?

Freeze this design before reading the new questions or measuring outcomes.

## Memory and supervision

Use the 168 shuffled fictional notes from the independent panel. Four local
Qwen3 4B writers and a coordinator propose initial room names in four
batches of 42. Pool identical names. Hold the note texts and IDs constant.
Compute possible undirected links from shared uncommon terms, names and
phrases in the authorized notes. No example questions or answers go into
the initial graph. The coordinator may read the whole authorized scope.
It cannot make a new grant.

Give the Memoria coordinator four successive batches of 14 resolved
practice lookups. For each batch retrieve two candidates before releasing
any corrections. A miss means the pair omitted a required source. A
trusted host supplies the ordered required source IDs. Learn from missed
pairs only. Keep failed single-source lookups in the counts. No answer
strings, evaluation feedback or test queries are inputs to the revision.
Deduplicate repeated training pairs.

The update is a Go learning rule, with Fari deciding link eligibility.
Record corrected associations, then generalize a link class to new pairs
once two different corrected pairs support that class at equal or higher
document frequency. Recompute room assignments from recurring words
on the two sides of missed joins. Group similar anchors and similar
references separately. Promote links that follow a supported room route.
No target room names, subject lists, domain dictionaries, answer values
or dataset-specific terms are supplied. Record every frozen revision.
The language model supplies initial names and interprets evidence. Its
weights do not change.

## Paired trials

Compare the same base lexical retrieval with a fixed graph (names and
phrases occurring in at most four notes) and with each of four learned
graphs. All modes may search the same full authorized scope. Keep the
best lexical hit and vary the second slot, favoring activated links.
All lookups run on the local signed Fari over Comlink connection to
Nectere. The limit is two returned notes and one fresh, constrained
Qwen3 4B call per question per mode. Use identical prompts and citation
rules. No history, hints, labels, retries based on grades, or weights
updated from answers. Score exact text ignoring case and surrounding
or repeated whitespace. Report complete source retrieval, exact answer,
and exact answer plus exact set of citations separately. Literal checks
cannot establish semantic sufficiency. Record missing evidence and
generation failures. The six arms share the same two-slot decoder.

Use four distinct panels of 8 joins, 3 singles and 2 unsupported probes
after successive waves. The chronological result is step i on panel i,
paired with flat and fixed on those same questions. Also replay every
snapshot on the same 4 panels for a matched learning curve. Reserve
the fifth panel of 12 joins, 4 singles and 4 unsupported probes as the
transfer check, comparing the final snapshot with flat and fixed. Test
sources must never be practice sources. Measure cross-room questions by
the two original room addresses and record post-update placement. No
test grades until all outputs are sealed. Use a separate process for
the reader and keep it blind to the key. A higher two-note fully cited
count is the primary comparison. Check single-note and abstention costs.
This is a small constructed task with correlated questions.
