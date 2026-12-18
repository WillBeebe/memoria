# Can a cold reader compose atomic memories?

Freeze the protocol before looking at scores. The primary question is whether a fresh Qwen3 8B, given all the tables and a start, can choose the final state on its first forward pass. No helper chooses a path or reweights the output. Report two hops and three hops separately. Keep chain composition by an engine and any scaffolded runs separate.

Use 16 synthetic blocks. For each of three stages in each block, generate a random permutation of the three states. Store three alternatives, each rotating its outputs by a different amount. Each of the 432 entries gets eight independent 14B votes. The teacher sees a local history and percentages of 12 draws from just one row (75% preferred, 12.5% each other). No block, route, adjacent table, start question or composed answer enters its prompt. Freeze the plurality of each row in a separate Memoria vote bank. Keep alphabetical tie breaks and errors.

For two hops take stages 2–3. For three take stages 1–3. Use all three starts and all combinations of the three alternatives for each stage. This gives 432 and 1,296 decisions. Display all three rows of each table in a block-specific shuffled order independent of the route. Distinct alphabets mark consecutive stages. No final answer or intermediate hint in the prompt. Compare to the true preferred destination and independently sampled stochastic endpoints. With symmetric noise and permutations, the preferred path ends in the most probable state. The random endpoint can differ.

Controls: hide each whole table separately and all tables, test a direct one-table read, reverse the presentation order of the tables while keeping the route fixed, and follow the stored rows exactly in Fari. For each stage cycle through its three alternatives holding everything else fixed and count groups for which all three student answers are right. They must change with the new route. Missing a stage leaves a balanced target for each identical prompt. Report matching on the learned tables separately from correctness on the hidden rules.

Use the same frozen ABC-restricted 8B logits throughout. A separate scaffold presents one local question per stage, with the student's own previous choice selecting the next input. It gets no correct intermediate answer. Attribute that score to the controller plus model. Use block-level uncertainty, since crossings are not independent trials. Report all scores, including failures. No tuning on this panel.

## Additional intermediate-state check

Before student inference, add a second full-table condition. Show exactly the same complete maps but request one state per stage in sequence. Limit each output to the three valid state names for that stage. Append only the student's own chosen symbol and the next stage label. Keep every row visible throughout. Never tell it which row to use or which symbol is right. Evaluate final accuracy and whether every intermediate matches the path implied by the stored tables. This structured read changes the question and compute budget. It remains distinct from both the single-token test and a controller selecting local prompts.

## Exploratory route notation

After observing the primary and labeled-state scores, test one further way of requesting the same states. Keep all supplied rows visible. Prime the output with the starting symbol and an arrow. Between predicted symbols append only an arrow separator. No lookup, corrected state, route example, or stage-specific question. Use the same blocked panel and valid alphabets. This is an exploratory format comparison on existing cases.

## Holdout after the arrow result

Keep the arrow format and alphabets fixed. Recombine full tables from three different blocks of the frozen library, using (b, b+5, b+10 modulo 16) for b = 0 through 7. All 27 variants and three starts give 648 three-step cases. Draw a new row order triple for each block from unused triples, ensuring no complete prompt repeats. Do not use targets to select cases. Verify no full question overlap, then reload the student. Score final state and entire trace. This tests new table combinations in the same symbolic domain. It reuses atomic memories.

## Merging paths

Checking the reshuffled panel without row order showed that all its map functions already appeared on the original grid. To test a different structure, keep all 648 cases, layouts, alphabets and arrow prompts, replacing just the first map. Read its three rows from distinct blocks b, j, k at the same variant. Choose the lexicographically first b < j < k excluding the other two stages' sources for which every variant has exactly two distinct outputs. Use only frozen votes for selection. This lets two starts converge, which no previous map allowed. The last two stages remain permutations, so the preferred endpoint is still the most likely. Check for overlap after discarding row order. Score all three choices, whole routes and the final destination. This follow-up tests a new routing structure on previously stored edges.
