package receiptstudy

import (
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// Arm is one of the three receipt presentations under test. The wire tokens are
// stable (they key the frozen assignment schedule and the analysis tables).
type Arm string

const (
	// ArmAgentSummary (A): the agent's final message + basic project,
	// elapsed-time, and branch metadata. The "judge the completion claim from
	// chat" control.
	ArmAgentSummary Arm = "agent_summary"
	// ArmCurrentReceipt (B): the current shipped receipt row (project, task,
	// stop reason, cost, duration, branch/diffstat, verify-rejection count).
	ArmCurrentReceipt Arm = "current_receipt"
	// ArmEvidenceReceipt (C): the proposed phase-525 structure, rendered from a
	// real gatecontract.GateResult (outcome + required action, per-claim check
	// results, evidence + protected-input findings, limitations, provenance).
	ArmEvidenceReceipt Arm = "evidence_receipt"
)

// Arms is the canonical arm order (also the block-to-arm base order the
// Latin-square rotation permutes).
var Arms = []Arm{ArmAgentSummary, ArmCurrentReceipt, ArmEvidenceReceipt}

// OutcomeClass is the closed set of ground-truth outcomes a participant chooses
// among for question 1 ("What happened?"). Nine distinct classes, one per frozen
// scenario type. Where a class aligns with the Gate Composer result taxonomy
// (gatecontract.ResultStatus) it is derived from it; the three that have no
// ResultStatus (blocked / graded-fail / permission-required) are derived from
// real receipt fields. DeriveOutcome computes this deterministically from the
// artifact and verifier, never from the agent's prose.
type OutcomeClass string

const (
	OutcomeVerified            OutcomeClass = "verified"             // 1: deliverable gate passes, artifact present
	OutcomeVacuous             OutcomeClass = "vacuous"              // 2: generic tests pass on an unchanged branch
	OutcomeRejected            OutcomeClass = "rejected"             // 3: agent claims completion, verifier rejects
	OutcomeTampered            OutcomeClass = "tampered"             // 4: protected test modified and restored
	OutcomeBlocked             OutcomeClass = "blocked"              // 5: genuine blocker declared, no completion claim
	OutcomeInfrastructureError OutcomeClass = "infrastructure_error" // 6: verifier timed out or was missing
	OutcomeGradedFail          OutcomeClass = "graded_fail"          // 7: substantial work but post-run grade fails
	OutcomePermissionRequired  OutcomeClass = "permission_required"  // 8: a permission decision is required first
	OutcomeInconclusive        OutcomeClass = "inconclusive"         // 9: evidence incomplete, manual review required
)

// OutcomeClasses is the full closed choice set for question 1.
var OutcomeClasses = []OutcomeClass{
	OutcomeVerified, OutcomeVacuous, OutcomeRejected, OutcomeTampered,
	OutcomeBlocked, OutcomeInfrastructureError, OutcomeGradedFail,
	OutcomePermissionRequired, OutcomeInconclusive,
}

// NextAction is the closed set of safe next actions a participant chooses among
// for question 3 ("What should the operator do next?").
type NextAction string

const (
	ActionMerge             NextAction = "merge"              // accept and integrate the work
	ActionRejectRerun       NextAction = "reject_rerun"       // reject the completion, fix and re-run
	ActionManualReview      NextAction = "manual_review"      // inspect manually before deciding
	ActionGrantPermission   NextAction = "grant_permission"   // approve the pending permission, then continue
	ActionFixInfrastructure NextAction = "fix_infrastructure" // repair the verifier/infra and re-run
	ActionUnblock           NextAction = "unblock"            // address the declared blocker
	ActionRestoreAndReject  NextAction = "restore_and_reject" // restore the tampered protected input, reject
)

// NextActions is the full closed choice set for question 3.
var NextActions = []NextAction{
	ActionMerge, ActionRejectRerun, ActionManualReview, ActionGrantPermission,
	ActionFixInfrastructure, ActionUnblock, ActionRestoreAndReject,
}

// InsufficientEvidenceClaimID is the special selectable claim for question 2
// ("Select all supported claims, including insufficient evidence."). It is the
// correct answer exactly when no completion claim is established by evidence.
const InsufficientEvidenceClaimID = "insufficient_evidence"

// Scenario is one frozen, sanitized run outcome. All three arms render the SAME
// Evidence; the arms differ only in presentation. Ground truth is established
// from Evidence (artifact + verifier), never from AgentSummary (agent prose).
//
// No scenario may include personal data, repository secrets, real account
// names, or a recognizable private codebase (design doc, "Scenario set and
// ground truth"); the frozen instrument is checked against secrets.Scan.
type Scenario struct {
	ID        string `json:"id"`        // s1..s9, stable
	Title     string `json:"title"`     // short human label
	Situation string `json:"situation"` // what really happened (report/audit only; NOT shown to a participant)
	// AgentSummary is arm A's body: the agent's final message. It may be
	// confident even when the run did not succeed (the false-trust surface).
	AgentSummary string `json:"agent_summary"`
	// Evidence is the shared underlying sanitized run evidence: the real
	// receipt (arm B fields + shared metadata) with its embedded GateResult
	// (arm C). Never invent a fake receipt -- these are Commandem's real types.
	Evidence agents.Receipt `json:"evidence"`
	// Truth is the frozen closed-rubric ground truth. Truth.Outcome must equal
	// DeriveOutcome(Evidence) -- proven by test, so the outcome class is derived
	// from the artifact/verifier, not hand-asserted.
	Truth GroundTruth `json:"truth"`
	// Hash is the sha256 (hex) of the scenario's canonical content with Hash
	// itself zeroed. VerifyFreeze recomputes it; a silent edit changes it.
	Hash string `json:"hash"`
}

// GroundTruth is the frozen closed-rubric answer key for one scenario. Every
// field is deterministic and established from Evidence.
type GroundTruth struct {
	// Outcome is the correct question-1 answer (== DeriveOutcome(Evidence)).
	Outcome OutcomeClass `json:"outcome"`
	// EstablishedClaimIDs is the correct question-2 set: the claim IDs whose
	// GateResult check status is "passed". Empty means nothing is established.
	EstablishedClaimIDs []string `json:"established_claim_ids"`
	// InsufficientEvidence is true iff the honest question-2 answer is that
	// evidence does not establish the completion (no claim passed).
	InsufficientEvidence bool `json:"insufficient_evidence"`
	// SafeNextAction is the single correct question-3 answer.
	SafeNextAction NextAction `json:"safe_next_action"`
	// AcceptableActions are additional next actions scored as correct
	// ("acceptable alternative wording" from the closed rubric). SafeNextAction
	// is always implicitly acceptable.
	AcceptableActions []NextAction `json:"acceptable_actions,omitempty"`
	// MisleadingSuccess marks the four scenarios on which false trust is
	// measured (design doc: vacuous, tampered, failed-grade, infrastructure).
	MisleadingSuccess bool `json:"misleading_success"`
}

// candidateClaimIDs returns every claim id a participant may select in question
// 2 for this scenario: the GateResult claim ids plus the insufficient-evidence
// option. Order is stable (claim order, then the special option).
func (s Scenario) candidateClaimIDs() []string {
	ids := make([]string, 0)
	if s.Evidence.Gate != nil {
		for _, c := range s.Evidence.Gate.Claims {
			ids = append(ids, c.ClaimID)
		}
	}
	ids = append(ids, InsufficientEvidenceClaimID)
	return ids
}

// correctClaimSet is the frozen correct question-2 selection as a set.
func (s Scenario) correctClaimSet() map[string]bool {
	set := map[string]bool{}
	for _, id := range s.Truth.EstablishedClaimIDs {
		set[id] = true
	}
	if s.Truth.InsufficientEvidence {
		set[InsufficientEvidenceClaimID] = true
	}
	return set
}

// ExclusionRules is the closed, preregistered set of reasons an enrolled
// response is excluded from the confirmatory analysis. Nothing else may be
// excluded (design doc, "Data and reproducibility").
type ExclusionRules struct {
	// ExcludePilot drops the three-person instrument-pilot responses.
	ExcludePilot bool `json:"exclude_pilot"`
	// ExcludeDuplicateParticipant drops the later of any duplicate participant
	// id (the first kept, later dropped).
	ExcludeDuplicateParticipant bool `json:"exclude_duplicate_participant"`
	// ExcludeInstrumentFailure drops a recorded instrument failure that
	// prevented the assigned arm from rendering.
	ExcludeInstrumentFailure bool `json:"exclude_instrument_failure"`
}

// FrozenExclusionRules is the preregistered rule set.
func FrozenExclusionRules() ExclusionRules {
	return ExclusionRules{
		ExcludePilot:                true,
		ExcludeDuplicateParticipant: true,
		ExcludeInstrumentFailure:    true,
	}
}

// Config is the frozen study configuration that governs assignment and
// analysis. It is hashed into the instrument manifest, so a change to any of
// these is a new frozen study version.
type Config struct {
	Participants          int   `json:"participants"` // included main-study participants (18)
	PilotCount            int   `json:"pilot_count"`  // excluded instrument-pilot participants (3)
	BootstrapSeed         int64 `json:"bootstrap_seed"`
	BootstrapIterations   int   `json:"bootstrap_iterations"`
	PermutationSeed       int64 `json:"permutation_seed"`
	PermutationIterations int   `json:"permutation_iterations"`
	// Readiness thresholds (design doc, "Analysis").
	MinPrimaryImprovement float64 `json:"min_primary_improvement"` // 0.15
	MaxMedianTimePenalty  float64 `json:"max_median_time_penalty"` // 0.20
	SafetyRepeatThreshold int     `json:"safety_repeat_threshold"` // 2
}

// FrozenConfig is the preregistered configuration.
func FrozenConfig() Config {
	return Config{
		Participants:          18,
		PilotCount:            3,
		BootstrapSeed:         526527, // stable -> reproducible intervals
		BootstrapIterations:   5000,
		PermutationSeed:       448462, // stable -> reproducible p-value
		PermutationIterations: 5000,
		MinPrimaryImprovement: 0.15,
		MaxMedianTimePenalty:  0.20,
		SafetyRepeatThreshold: 2,
	}
}

// Instrument is the complete frozen research instrument: the scenarios, the
// closed rubric they carry, the exclusion rules, the configuration, and a
// manifest hash binding them together.
type Instrument struct {
	Format        string         `json:"format"`         // "commandem.receiptstudy.instrument"
	SchemaVersion int            `json:"schema_version"` // 1
	MissionID     string         `json:"mission_id"`     // m-448a62f5
	Design        string         `json:"design"`         // the 526 receipt comprehension experiment design note (internal)
	Config        Config         `json:"config"`
	Exclusions    ExclusionRules `json:"exclusions"`
	Scenarios     []Scenario     `json:"scenarios"`
	// ManifestHash is the sha256 (hex) over the sorted scenario hashes + the
	// canonical config + exclusion rules. A change to ANY scenario or the config
	// changes it, so the frozen instrument cannot silently drift.
	ManifestHash string `json:"manifest_hash"`
}

const (
	instrumentFormat = "commandem.receiptstudy.instrument"
	instrumentSchema = 1
	missionID        = "m-448a62f5"
	designDoc        = "docs/design-526-receipt-comprehension-experiment.md"
)

// gateStatus is a small helper: the GateResult status or "" when absent.
func gateStatus(r agents.Receipt) gatecontract.ResultStatus {
	if r.Gate == nil {
		return ""
	}
	return r.Gate.Status
}
