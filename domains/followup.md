# Exploratory second pass

The primary run showed many D replies and strong topic classification. Freeze the original answers and scores. For a diagnostic, use each of the same 288 topic predictions to extract only that row. Ask another fresh Qwen3 8B process to choose a source using the same question, count syntax, column order and instruction as the original. Repeat for rotated source letters. This hides distracting rows and supplies the first model decision as a topic name. No labels or forecasts are used in extraction. Compare decision accuracy, prediction accuracy and invariance to letter reassignment with the primary run. This reuses the test cases and is exploratory.

Also evaluate Fari on the same fixed Qwen topic predictions with the 4 and 16 event snapshots. Report alongside the 64 event policy. Keep the same tie break and strict scoring. No changes to the primary policy or prompt.
