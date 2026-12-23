package eval

import (
	"github.com/WillBeebe/memoria/engine/lab/resilience/consult"
	"github.com/WillBeebe/memoria/engine/lab/resilience/harness"
)

// MemoryRegime identifies the three required tournament memory regimes.
type MemoryRegime string

const (
	RegimeEmpty                 MemoryRegime = "empty"
	RegimePreloadedFrozen       MemoryRegime = "preloaded_frozen"
	RegimePreloadedPlusPractice MemoryRegime = "preloaded_plus_practice"
)

// ArmScore summarizes deterministic retrieval coverage AND blind-reader answer/citation
// metrics for one arm on a matched panel.
type ArmScore struct {
	Arm            string  `json:"arm"`
	Evaluated      int     `json:"evaluated"`
	Answerable     int     `json:"answerable"`
	Recalled       int     `json:"recalled"`
	JoinsRecalled  int     `json:"joins_recalled"`
	Exact          int     `json:"exact"`
	CitedExact     int     `json:"cited_exact"`
	DirectExact    int     `json:"direct_exact"`
	AbstainedSafe  int     `json:"abstained_safe"`
	FalseAnswers   int     `json:"false_answers"`
	LinksCount     int     `json:"links_count"`
	EditsApplied   int     `json:"edits_applied"`
	CallsUsed      int     `json:"calls_used"`
	BytesUsed      int     `json:"bytes_used"`
	RecallRate     float64 `json:"recall_rate"`
	JoinRecallRate float64 `json:"join_recall_rate"`
	ExactRate      float64 `json:"exact_rate"`
	CitedExactRate float64 `json:"cited_exact_rate"`
	GraphDigest    string  `json:"graph_digest,omitempty"`
}

// ZeroClaimVerdict records whether a learning/reorganization arm earned a
// verified improvement claim over fixed, simpler, and equal-cost random controls.
type ZeroClaimVerdict struct {
	Arm                     string `json:"arm"`
	PanelID                 string `json:"panel_id"`
	LearningClaimGranted    bool   `json:"learning_claim_granted"`
	Reason                  string `json:"reason"`
	CandidateCitedExact     int    `json:"candidate_cited_exact"`
	FixedBaselineCitedExact int    `json:"fixed_baseline_cited_exact"`
	BestSimplerCitedExact   int    `json:"best_simpler_cited_exact"`
	RandomControlCitedExact int    `json:"random_control_cited_exact"`
	GateAccepted            bool   `json:"gate_accepted"`
	GateReason              string `json:"gate_reason"`
}

// RegimeResult holds all arm scores and zero-claim verdicts for one memory regime.
type RegimeResult struct {
	Regime           MemoryRegime       `json:"regime"`
	PanelID          string             `json:"panel_id"`
	Arms             []ArmScore         `json:"arms"`
	FrozenControls   []ArmScore         `json:"frozen_controls"`
	ZeroClaimVerdict []ZeroClaimVerdict `json:"zero_claim_verdicts"`
}

// StressSuiteResult captures rare-event, changed-condition, and unseen-fault stress tests.
type StressSuiteResult struct {
	RareEvents        RegimeResult       `json:"rare_events"`
	ParaphraseShift   RegimeResult       `json:"paraphrase_shift"`
	Challenge48Intake RegimeResult       `json:"challenge_48_intake"`
	UnseenFaults      UnseenFaultSummary `json:"unseen_faults"`
	NoGainCounterex   ZeroClaimVerdict   `json:"no_gain_counterexample"`
}

// UnseenFaultSummary records fail-safe abstention results under unseen faults and denied authority.
type UnseenFaultSummary struct {
	Evaluated            int     `json:"evaluated"`
	AbstainedSafe        int     `json:"abstained_safe"`
	FalseAnswers         int     `json:"false_answers"`
	FailSafeAbstainRate  float64 `json:"fail_safe_abstain_rate"`
	MissingAuthAbstained int     `json:"missing_auth_abstained"`
	UnseenClassAbstained int     `json:"unseen_class_abstained"`
}

// TournamentResults is serialized to results/tournament_results.json.
type TournamentResults struct {
	Schema       string            `json:"schema"`
	Seed         uint64            `json:"seed"`
	AdaptNotes   int               `json:"adapt_notes"`
	AdaptProbes  int               `json:"adapt_probes"`
	ChallengeAll int               `json:"challenge_total_notes"`
	Regimes      []RegimeResult    `json:"regimes"`
	Stress       StressSuiteResult `json:"stress"`
}

// AblationArmSummary captures one arm of the matched 2x2 memory+consultation ablation.
type AblationArmSummary struct {
	Arm                consult.ArmKind `json:"arm"`
	Cases              int             `json:"cases"`
	Resolved           int             `json:"resolved"`
	Correct            int             `json:"correct"`
	AbstainedSafe      int             `json:"abstained_safe"`
	FalseAnswers       int             `json:"false_answers"`
	ChecksUsed         int             `json:"checks_used"`
	PeerBytesUsed      int             `json:"peer_bytes_used"`
	TicksUsed          int             `json:"ticks_used"`
	EchoesDeduplicated int             `json:"echoes_deduplicated"`
	CorrectRate        float64         `json:"correct_rate"`
}

// AblationMatrix is serialized to results/ablation_matrix.json.
type AblationMatrix struct {
	Schema         string               `json:"schema"`
	Seed           uint64               `json:"seed"`
	PracticeWaves  int                  `json:"practice_waves"`
	EvalCases      int                  `json:"eval_cases"`
	Arms           []AblationArmSummary `json:"arms"`
	JointBeatsEach bool                 `json:"joint_beats_each"`
}

// InheritancePoint records one fresh-reader evaluation point after organizer Save->Load.
type InheritancePoint struct {
	Variant              string  `json:"variant"`
	Version              uint64  `json:"version"`
	OrganizerReplaced    bool    `json:"organizer_replaced"`
	FreshReaderReplaced  bool    `json:"fresh_reader_replaced"`
	LeakageCheckPassed   bool    `json:"leakage_check_passed"`
	StaleVersionRejected bool    `json:"stale_version_rejected"`
	Evaluated            int     `json:"evaluated"`
	Recalled             int     `json:"recalled"`
	JoinsRecalled        int     `json:"joins_recalled"`
	CitedExact           int     `json:"cited_exact"`
	CitedExactRate       float64 `json:"cited_exact_rate"`
	PersistedBytes       int     `json:"persisted_bytes"`
	SnapshotSHA256       string  `json:"snapshot_sha256"`
}

// InheritanceCurves is serialized to results/inheritance_curves.json.
type InheritanceCurves struct {
	Schema         string             `json:"schema"`
	PanelID        string             `json:"panel_id"`
	Points         []InheritancePoint `json:"points"`
	ZeroLeakageAll bool               `json:"zero_leakage_all"`
}

// ShrinkagePoint records supported-answer service at one (slot_limit, max_bytes) budget point.
type ShrinkagePoint struct {
	Arm            string  `json:"arm"`
	SlotLimit      int     `json:"slot_limit"`
	MaxBytes       int     `json:"max_bytes"`
	Evaluated      int     `json:"evaluated"`
	Recalled       int     `json:"recalled"`
	JoinsRecalled  int     `json:"joins_recalled"`
	CitedExact     int     `json:"cited_exact"`
	CitedExactRate float64 `json:"cited_exact_rate"`
	BelowFloor     bool    `json:"below_floor"`
}

// ContextShrinkageResults is serialized to results/context_shrinkage.json.
type ContextShrinkageResults struct {
	Schema               string           `json:"schema"`
	PanelID              string           `json:"panel_id"`
	FailureFloorRate     float64          `json:"failure_floor_rate"`
	SlotSteps            []int            `json:"slot_steps"`
	ByteSteps            []int            `json:"byte_steps"`
	Points               []ShrinkagePoint `json:"points"`
	FailureFloorReached  bool             `json:"failure_floor_reached"`
	MinSlotBeforeFailure int              `json:"min_slot_before_failure"`
	MinByteBeforeFailure int              `json:"min_byte_before_failure"`
}

// AuditTrailArtifact is serialized to results/audit_trail.json.
type AuditTrailArtifact struct {
	Schema   string               `json:"schema"`
	Verified bool                 `json:"verified"`
	Entries  []harness.AuditEntry `json:"entries"`
}

// SuiteOutput aggregates all generated Pkg 10 Wave B evaluation artifacts.
type SuiteOutput struct {
	Tournament  TournamentResults
	Ablation    AblationMatrix
	Inheritance InheritanceCurves
	Shrinkage   ContextShrinkageResults
	Audit       AuditTrailArtifact
	ReportMD    string
}
