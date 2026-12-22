# Paired wording stress test

The original 56 practice questions caused only three two-slot misses.
After the original training and before any probe generations or grades,
request a second wording of each question, keeping IDs, notes and answers
unchanged. Ask the writer to paraphrase references to the target attribute
while leaving enough anchor information to identify an entity. The writer
does not see the retrievals, revisions, prompts, model outputs or grades.

Restart from the identical initial catalog. Repeat the entire protocol
including training, held-out probes, identical controls and final transfer
with these new wordings. Freeze the same learning and answer policies for
both conditions. Report separately. These are correlated formulations
of the same tasks and do not double the number of independent questions.
No choice of preferred condition based on results.
