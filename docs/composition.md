# Can a new 8B connect separate memories?

**Yes, in a small symbolic task.** A fresh Qwen3 8B correctly completed **627 of 648 three-step routes (96.8%)** on a follow-up where two paths could converge for the first time. The Qwen3 14B had only forecast individual transitions. It never saw a route question. The 8B saw all the relevant rows and chose each successive symbol itself.

How we asked mattered. On the original three-step panel, asking for one final letter scored 33.3%. Asking the same model to complete a chain of arrows reached 97.4%. This shows that the frozen reader can combine supplied memories in this format. The test assumes the right tables have already been retrieved. It measures neither autonomous retrieval nor a change to the model's weights.

[Protocol and follow-ups](../compose/protocol.md) · [Recorded results](../compose/results/score.json) · [Memory snapshots](../compose/results/manifest.json) · [Fari controller](../compose/route.fari)

## An example

A route starts at 2. The following is one of the actual three-step prompts, with the rows shown in the same order.

| Stage 1 | Stage 2 | Stage 3 |
|---|---|---|
| 2 → R | P → X | Z → B |
| 3 → P | R → Y | X → A |
| 1 → Q | Q → Z | Y → C |

The most probable route is **2 → R → Y → C**. No individual memory says that 2 leads to C. The question is whether the reader can recover that relationship. The replay lets you change each map while keeping the others and the start fixed.

## What reached the right endpoint?

Each column counts correct preferred destinations. All models used pinned Qwen3 Q8_0 weights. Scores cover 16 independent blocks, crossing three alternatives for every stage and three possible starting states.

| Reader | Two steps / 432 | Three steps / 1,296 |
|---|---:|---:|
| No tables, or any one table hidden | 144 | 432 |
| 8B, one final letter | 144 | 432 |
| 8B, same tables shown in reverse order | 146 | 432 |
| 8B, one output per labeled stage | 166 | 517 |
| 8B, arrow notation (exploratory) | **430** | **1,262** |
| Fari passes each 8B choice into a local question | **418** | **1,254** |
| Fari follows the stored tables directly | 432 | 1,296 |

**One answer.** The model saw every required table with all three rows. The output was the highest scoring A, B or C token at the first response position. This constrained test gives the model no intermediate output. It says little about other prompting methods or unrestricted generation.

**One state at a time.** The model saw the same tables throughout. A fixed stage label preceded each output. The allowed alphabet changed by stage. The next input contained the model’s chosen symbol, even if wrong. Only 102/432 two-step and 316/1,296 three-step runs got every state right. Endpoint accuracy was 38.4% and 39.9%. For this labeled format, resampling whole blocks gave descriptive 95% intervals of 36.1–40.7% and 36.7–43.4%. The two tasks reuse maps, and many prompts repeat across blocks. Treat these as synthetic comparisons.

**Following arrows.** After seeing those scores, we tried asking the 8B to complete a route in the same notation used for the maps. The runner starts with the given symbol and an arrow. It appends only the student's own choice and an arrow before the next step. At each step the student chooses among three valid symbols. It sees every row. No code selects a row for it. This changed the instruction and answer format, so punctuation alone cannot explain the result.

On the original panel it got 430/432 two-step destinations (99.5%) and 1,262/1,296 three-step destinations (97.4%) right. Every state was correct on 429 and 1,262 routes respectively. These are exploratory scores on a panel already inspected. See the two follow-ups below.

**One table at a time.** For each input and local table the model was asked for one output, using A/B/C as the names for the three possible states. Of 432 local entries it read 427 correctly. We recorded all local answers in advance, including for inputs off the correct path. Fari starts at the requested state and uses the model's previous choice to select the next question. No correct intermediate state enters the controller. This changes both the prompt format and who tracks the route. Its 96.8% is a system result.

**Direct lookup.** Combining eight teacher votes per entry recovered all 432 hidden transitions, including one tied plurality resolved alphabetically. Fari can therefore follow the tables exactly without an 8B call. This is the simplest choice when the transition schema and inputs are already known.

## Predicting a preference versus a random event

A stage follows its preferred transition 75% of the time. The other two states each get 12.5%. On the original panel every hidden map is a permutation, so the most likely destination follows the preferred edges. The probability of that destination after h steps is 1/3 + (2/3)(5/8)^h. Even perfect lookup gives about 59.4% and 49.6% expected accuracy on the next randomly sampled event.

On the actual draws, lookup got 270/432 and 630/1,296 correct. The controller with local 8B choices got 263 and 618. Labeled intermediate outputs got 137 and 436. Arrow outputs matched 268/432 (62.0%) and 631/1,296 (48.7%) actual draws. The one additional hit over exact lookup in the three-step sample does not establish an advantage.

## Did each memory matter?

In each block the three alternatives for a stage rotate its output by 0, 1 or 2. For any start and fixed other stages, those three choices give different preferred destinations. Every distinct prompt with one table hidden has exactly balanced answers. No deterministic reader of those prompts can exceed one third on this grid.

For a stricter check, group paths in triples varying just one stage. Count the triples with all three endpoints right. With labeled output the 8B got only 1/144 triples completely right when varying the first of two stages. For three stages the corresponding counts were 28/432, 109/432 and 152/432 from first to last. The detailed scores include both changed answers and fully correct triples. In arrow notation, the corresponding three-stage scores were 398/432, 403/432 and 417/432. Changing the first map was hardest for both formats.

## Fresh questions after choosing the format

**Shuffled tables.** We froze the arrow prompt, reloaded the 8B and picked each of three maps from a different block. No complete prompt repeated. All three steps were correct on [627/648 cases](../compose/results/holdout/score.json) (96.8%). Sorting the rows exposed a limitation. There were only 324 distinct combinations of functions and starting state, all present in the original panel. This tests new presentations of familiar structures.

**Merging paths.** We then assembled the first table from three separate blocks, keeping each row intact. Two inputs now lead to the same output. This is impossible for the original permutation maps. The remaining two maps still permute the states, so the most likely destination still follows the preferred path. We kept the prompt format and all other rows fixed relative to the shuffled test.

The 8B got [627/648 whole routes](../compose/results/merge/score.json) right again, with different errors across the eight blocks. It picked the correct state 639 times at the first step, 633 at the second and 627 at the third. All 486 distinct combinations of functions and start were absent from both earlier sets even after sorting the rows. For 465 of them, it got every step right in every layout tested. Fari lookup reached 648/648. Neither follow-up sampled random events.

These are small synthetic maps with three choices per step. The follow-ups reuse individual teacher forecasts. They test how the 8B combines those forecasts. They do not establish that this beats code on known tables, that a 14B is necessary to write the tables, or that the result transfers to other domains.

## Reproduce the run

From the Memoria root use `make compose` with Node 22+ and Python 3.11+. This replays all saved outputs, rebuilds the libraries and runs the [independent audit](../compose/audit.py) offline. Use `make verify` with the [Fari compiler](../README.md#reproduce-the-experiments) to regenerate the runtime and build `build/Compose.html`. Every route in the interactive replay is checked against the recorded choices. Its rows are sorted for display.

The [generator](../compose/design.cjs) draws 12 fresh outcomes per teacher forecast. The teacher sees six random symbols and local frequencies. It gets neither stage names nor adjacent rows. The 3,456 one-step forecasts use 41,472 synthetic observations. Eight hard votes determine each entry. These are separate forecast banks with recorded provenance. They stay outside the observation publisher. A new reader loads the three frozen banks in a different process. No gradients, chat history, answer feedback or reused attention state enter student inference.

For optional new inference, work on a separate copy with the [pinned GGUF files and CUDA build](handoff.md#reproduce-and-inspect) and an otherwise empty scratch directory. Results can vary with hardware and library versions.

1. Run `node compose/design.cjs`. Copy only `build/compose/teacher.in`, `handoff/prefill.cpp`, `compose/infer.sh` and `compose/rollout.py` to the scratch directory. Run `bash infer.sh compile` then `bash infer.sh teacher` there. The original teacher run used the equivalent ABC-only reader. Bring back `teacher.jsonl` to `compose/results/`.
2. Run `node compose/freeze.cjs` and `node compose/prompts.cjs`. Send only `build/compose/student.in`. No labels or test targets are needed by the runner. Identical prompts reuse their scores. The inference batch has eight isolated sequences with state cleared between batches.
3. In the scratch directory, run `bash infer.sh student`. Copy `student.jsonl`, `step1.jsonl` through `step3.jsonl` and `arrow1.jsonl` through `arrow3.jsonl` into `compose/results/`. The script runs the labeled and exploratory formats separately.
4. Run `node compose/follow.cjs`. Copy the recorded JSONL files into `build/compose/`. There run `python3 ../../compose/rollout.py --replay`, repeat with `--arrows`, then run `python3 ../../compose/score.py`. Compare generated scores and digests against the published panel before updating any fixtures.
5. Run `node compose/recombine.cjs` and repeat with `--merge`. For each of `holdout` and `merge`, send only its `student.in` from `build/compose/` to a fresh inference directory with the same runner, reader, libraries and 8B weights. Run `python3 rollout.py --run --arrows`. Save its three arrow JSONL files under the corresponding `compose/results/` subdirectory. Rebuild the scores with the replay and [follow-up checks](../compose/holdout.py) in `compose/verify.sh`. The checked-in scores include digests of the inputs and model outputs.
