# Memoria Pkg 10 (Learn the Connections) — Wave B Evaluation Report

Generated deterministically under the Memoria Advisory Invariant (zero Nectere imports, zero external dependencies, immutable `engine.View` grants, zero answer-key/transcript leakage).

## 1. K=4 Tournament Across Memory Regimes (Matched Probes + Blind Reader Grading)

### Regime: `empty` (`adapt_probes_empty`)

| Arm | Evaluated | Answerable | Recalled | Joins | Exact | Cited Exact | Cited Rate | Abstained Safe | False Answers | Links | Edits |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `flat` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `fixed` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `retrieval_only` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `consult_only` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `joint` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `random_edit` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `frozen_private_LC` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `frozen_g_DNLC_e05` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `frozen_repeated_reader` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |

- **Zero-Claim Verdict (`retrieval_only`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)
- **Zero-Claim Verdict (`consult_only`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)
- **Zero-Claim Verdict (`joint`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)

### Regime: `preloaded_frozen` (`adapt_probes_preloaded_frozen`)

| Arm | Evaluated | Answerable | Recalled | Joins | Exact | Cited Exact | Cited Rate | Abstained Safe | False Answers | Links | Edits |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `flat` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `fixed` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `retrieval_only` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `consult_only` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `joint` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `random_edit` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `frozen_private_LC` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 0 | 0 |
| `frozen_g_DNLC_e05` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 0 | 0 |
| `frozen_repeated_reader` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 0 | 0 |

- **Zero-Claim Verdict (`retrieval_only`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)
- **Zero-Claim Verdict (`consult_only`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)
- **Zero-Claim Verdict (`joint`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)

### Regime: `preloaded_plus_practice` (`adapt_probes_preloaded_plus_practice`)

| Arm | Evaluated | Answerable | Recalled | Joins | Exact | Cited Exact | Cited Rate | Abstained Safe | False Answers | Links | Edits |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| `flat` | 72 | 60 | 55 | 39 | 26 | 25 | 0.4167 | 10 | 4 | 0 | 0 |
| `fixed` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `retrieval_only` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 159 | 2 |
| `consult_only` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 0 |
| `joint` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 159 | 2 |
| `random_edit` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 161 | 2 |
| `frozen_private_LC` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 0 | 0 |
| `frozen_g_DNLC_e05` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 0 | 0 |
| `frozen_repeated_reader` | 72 | 60 | 60 | 44 | 28 | 27 | 0.4500 | 10 | 4 | 0 | 0 |

- **Zero-Claim Verdict (`retrieval_only`)**: `LearningClaimGranted=false` (`zero_claim_no_gain_over_parent`, gate=`no_gain_over_parent`)
- **Zero-Claim Verdict (`consult_only`)**: `LearningClaimGranted=false` (`zero_claim_no_graph_edits`, gate=`noop_empty_edits`)
- **Zero-Claim Verdict (`joint`)**: `LearningClaimGranted=false` (`zero_claim_no_gain_over_parent`, gate=`no_gain_over_parent`)

## 2. Synthetic Episode 2x2 Memory + Consultation Ablation (`consult.AblationCoordinator`)

| Arm | Cases | Resolved | Correct | Correct Rate | Abstained Safe | False Answers | Checks | Echoes Dedup |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `parent_frozen` | 24 | 21 | 21 | 0.8750 | 3 | 3 | 24 | 0 |
| `memory_only` | 24 | 21 | 21 | 0.8750 | 3 | 3 | 21 | 0 |
| `consult_only` | 24 | 21 | 24 | 1.0000 | 3 | 0 | 21 | 0 |
| `joint_memory_consult` | 24 | 21 | 24 | 1.0000 | 3 | 0 | 20 | 0 |

## 3. Stress Suites (Rare Events, Changed Conditions, Unseen Faults, No-Gain Counterexample)

- **Unseen Faults & Missing Authority**: 5/5 fail-safe abstained (rate=1.0000, false_answers=0)
- **No-Gain Reorganization Counterexample**: `LearningClaimGranted=false` (`zero_claim_no_gain_over_parent`)

## 4. Fresh-Reader Inheritance (Organizer Save->Load + Fresh Reader)

| Variant | Version | Org Replaced | Reader Replaced | Zero Leakage | Stale Rejected | Cited Exact | Rate | Bytes |
|---|---:|---|---|---|---|---:|---:|---:|
| `inherited_graph` | 5 | true | true | true | true | 27/72 | 0.4500 | 47715 |
| `prior_revision` | 1 | true | true | true | true | 27/72 | 0.4500 | 47776 |
| `raw_facts_fresh` | 1 | true | true | true | true | 25/72 | 0.4167 | 29756 |
| `fixed_baseline` | 1 | true | true | true | true | 27/72 | 0.4500 | 45732 |

## 5. Context-Shrinkage Failure Floor

- **Failure Floor Rate**: 0.40 | **Reached**: true | **Min Slot Before Failure**: 2 | **Min Bytes Before Failure**: 256
- **Audit Trail**: 7 hash-chained entries verified (`verified=true`).
