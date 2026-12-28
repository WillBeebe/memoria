# How little evidence does a new reader need?

Use the existing pinned 10,000-text archive. Five independent Go writers
see only the texts assigned by book ID modulo five. Each writer catalogs
locations containing decimal numerals without seeing a question. Keep
the five outputs separate and pin them with the archive version. No
answer, rating or model output enters a writer's stream.

## Main panel

Freeze 24 comparison questions with two or three sources each. Each asks
for a minimum or maximum and the numbers behind the choice. Give every
part a natural-language clue. Use distinct writers within each question.
Keep expected values and uniquely located source spans in the referee.
Questions were written using the corpus. They are not an unbiased sample
of reader queries. Never select or drop a question based on model results.

Measure three separate tasks.

* Supply the referenced passage from each book as an oracle for reasoning.
  Compare the shared index with each source book identified and with no
  book IDs. Rank numeric passages by clue words and their proximity to
  the number. Keep the rankings fixed across evidence budgets.
* Give a fresh Qwen3 4B reader the question and numbered evidence slots.
  Independently test 1, 3, 7, 15 and 31 whitespace words per book, centered
  on the selected number, and the full human-marked passage. No conversation
  history. Measure total prompt tokens separately. Supply no answer key,
  book IDs, offsets or routing scores to the model. The one-word test
  gives an explicit number per slot and relies heavily on retrieval.
* Count the correct winning slot alone, all supporting values together
  with the winner, and the latter with all selected source locations
  matching the evidence key. Report abstentions and errors. A passage
  can contain the right number by accident. Location agreement alone
  does not mean the displayed fragment independently explains the fact.

Use controls with the question alone, one source omitted in turn, and
the winning and losing values exchanged in the number-only condition.
Score each substitution against the changed values. All interventions
are local to the prompt. No probe changes shared memory. Fix the primary
threshold at 90% joint answers across all 24 cases, rounded up to 22.
Report outcomes even when no budget reaches the threshold. These budgets
limit the model's evidence, not the context read by the search algorithm.

## Authorship panel

A separate eight-question test uses human-selected passages from four
books apiece. The reference names an author without naming that person in
the question. Exactly one of three candidate excerpts connects the same
author to the requested city or work. Expose no book IDs. Use a single
fresh message, require both a letter and the corresponding open text answer.
Compare full passages with a manually extracted representation retaining
only the surname in the first passage and each candidate's surname plus
its city or work. The latter is an upper bound with human extraction.

Controls remove the first passage or the correct candidate, or rotate the
first surname to another candidate. Ask for abstention when a link is
missing. Keep the option order fixed, score rotated answers against the
changed link, and report both selection and exact normalized answer accuracy.
These selected passages test composition independently of archival search.

## Format follow-up

The first authorship run emitted a letter in both fields throughout.
Archive those results. Specify which field receives the text and which
receives a letter. Reuse exactly the same evidence and controls, model,
sampling parameters and response schema. This is an exploratory correction
on the same eight items. Do not change the original scores.

## Routing and arithmetic follow-up

The primary panel revealed dates confused with day numbers or index
references and correct values paired with incorrect comparisons. Keep
all original results. Test a separate controller on this development
panel and 12 new two-book cases selected independently of scores. Rank
the same indexed windows, favor four-digit calendar years (1000–2099)
for time questions and adjacent units for measurements. Do not consult
any answer values or book IDs to rank a global request. Keep both the
original and revised rankings for the new cases. Verify no shared volumes
with development and no two sources with the same writer in a question.

In a second mode, Qwen3 receives only the natural comparison question
and chooses min or max. Pass one selected integer at a time to a Fari
comparison rule. Track the best number and slot, stop on a missing input
or a tie for first. Score all the supporting integers and exact locations
as before. Count the model's input tokens and the controller's numeric
inputs separately. The routing clues and 31-word search windows remain
external to that model prompt. Also retest direct generation with the
revised one-word evidence. Use the same model and prompt settings.

## Missing writer and operation wording checks

The operation selector always emitted min, so repeat only the operation
request with an explicit direction legend. Keep the same evidence. Results
on all 36 cases are now exploratory for this change.

Also test an actual loss of access. For each original book probe, exclude
the entire writer that owns the required volume from the global candidate
pool. Run the same 7-word comparison for all remaining sources, excluding
that writer from every slot, even the unaffected slots. There are 56
interventions. This simulates a missing partition without giving a
missing-data marker. Report correct numbers and conclusion separately
from matching every source, which is impossible by design.

## Can five model writers prepare the authorship memory?

Reuse all 32 selected passages from the eight authorship questions. Keep
them in book number order within their writer, without the original groups,
questions, answers or candidate labels. Use five independent processes with
the same frozen Qwen3 weights, one message per excerpt. Extract the person,
relation (work or birth) and title or city. Require the named strings to
occur in the passage and retain origin IDs. Keep failures. This is an
exploratory test on already seen cases, with human selection of the passages.

Start the reader with only a natural question and access to the pooled
records. Find one starting passage by lexical overlap and compare two
conditions. Send the extracted surname plus all opposite-relation records,
or follow the surname in software and send only the surname and the matching
record. Reject ambiguous or missing surname matches in the second mode.
Also try the question alone. Score surname and open-text answer together
and verify both book IDs independently. Repeat the compact retrieval with
each required writer excluded in turn. These tests measure a local join
over 32 records, separate from the numeric search over 10,000 books.

The first five writers called all 32 passages works, including every
birth notice. Save the original replies. In a second run let the host use
the literal phrase “was born” to select an extraction instruction and
relation. Request only a person and value, with the same validation on
the output. Reuse all passages, preserve both sets of writer receipts,
and label this intervention exploratory. Do not revise the prompts again.
