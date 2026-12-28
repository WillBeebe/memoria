# Planning a lookup from a question

Freeze this design before inspecting the new questions or model replies.
The previous 36 comparisons were used to develop the earlier study.
Add 12 comparisons from other books, collected independently. Keep the
eight author questions separate. Use the same 10,000 books and the same
32 previously selected author passages. Writers receive no new input.
Use Qwen3 4B as in the earlier study, with fresh messages, zero temperature,
seed 17, 1,024 context slots and up to 160 generated tokens for a plan.

Only a natural question enters the planner. Test the question alone,
then three lengths of fixed, example-free tool instructions. All panels
share one decoder contract. It offers four operations and an array of
one to three search strings. No option count, task type, topic, book ID,
query template populated with entities, past messages, retrieved text,
expected answer or feedback may be supplied. Keep missing and malformed
plans. No retries based on grades. Use zero book tokens in the model.
Report input, generated plan and input plus output separately.

Run the previous unit-aware global search unchanged, with no book ID,
on each numeric query. Pass the chosen integers in order to Fari. For
birthplace and title, start with a single generated query over the
existing writer records. Verify relationship direction and select a
unique matching surname in Fari. Where the plan, evidence or decision
is unusable, abstain. Answer with stored data. No second generation.
Log and freeze plans and search outputs before evaluating them.

Count a numeric success only with all expected integers in order and
the correct winning slot. Count author surname and exact normalized
answer together. Also count these successes with every reference book
and numeric word address. Record correct operation and query count
separately. Use the previous 90% target per numeric panel. If it fails,
report the smallest tested input tied for the best score on the previous
36, then report that condition on the new panel even if another does
better there. Compare against earlier hand-clue routing with the
operation legend. Cross the executed searches between questions of
equal arity as a negative control. Remove each retrieved operand in
turn to test explicit missing evidence. Report any subsequent changes
as exploratory, retaining the original runs.

## Exploratory model comparison

Some initial plans selected birthplace on comparisons or guessed values
inside query strings. The numeric ranker uses only letter terms and gives
no credit to bare guessed digits. Repeat all four budgets unchanged with
the locally installed Qwen3 30B-A3B. Preserve all Qwen3 4B results. Compare
the two models separately using identical questions, operations, search
and grading. Make no changes to the new cases.

## Exploratory shared property

The free-form plans often lost the event or unit, and models sometimes
repeated one operation across the panel. Test a second tool with the
same four possible actions expressed in natural words. Ask for the
subjects in order, a shared event or unit, then the selection. A time
selection supplies “year” in each search. A numeric selection repeats
the shared property for each subject. A title or birthplace request
searches for one subject. These transformations receive no question
text, examples or evaluator inputs. Repeat the question alone and two
fixed instructions with both models. Keep the same retrieval rules,
frozen questions and grading. This is a follow-up on seen questions.

## Final validation of property lookup

Without looking at the next questions, freeze the Qwen3 4B fields,
hint and details prompts. Select details as primary on the previous 36.
Check all three on another 12 questions in 28 new books, balanced between
minimum and maximum within each arity. Report the literal question even
when it fails. Compare identical plans with and without a property
vocabulary written after examining the earlier plans. It normalizes
property words, supplies default measurement units when omitted and joins
the identifying fragments of an author request. The vocabulary receives
no question, label or book identity. Keep the original ranker. Compare
the paired details results before drawing conclusions. Freeze the
vocabulary before validation. Archive and report all three conditions.
