// Package missionstep derives, for one roadmap Mission, how far the REAL
// work has gotten -- independent of registry.Mission.Status, which only
// records human scheduling intent ("when should someone work on this").
//
// Trigger (docs/design-mission-phase-trust.md): the evidence that could
// answer "has this actually been attempted/evaluated/landed" already
// exists, scattered across internal/agents (AgentRun.MissionRef,
// Receipt.MissionRef/Gate/Graded/VacuousVerify), internal/sessiongraph
// (Anchor, the pre-MissionRef session->Mission link), internal/operation
// (Lane.MissionRef/State/Branch), and git commit trailers -- but nothing
// joins it into one read. `cmd/commandem/week.go`'s joinWeekReceiptRefs
// does this join correctly for one surface (weekly commitments); this
// package generalizes the pattern to every Mission, everywhere.
//
// Derive is PURE: it takes already-gathered evidence and returns a Result,
// with no I/O of its own. The one evidence source that needs a subprocess
// -- whether a commit on the project's default branch carries a
// `Mission: <id>` trailer -- lives in land.go (LandEvidence/
// LandEvidenceSet) and is computed separately, then injected via
// Input.Land. This mirrors the rules.Bucket / internal/rules split the
// attention policy already uses (docs/status-and-stream.md "How
// `commandem status` works"): the derivation is unit-testable without a repo on disk, and the
// git probe is unit-tested on its own with real temp repos.
package missionstep

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Scarcrux/commandem/internal/agents"
	"github.com/Scarcrux/commandem/internal/gatecontract"
	"github.com/Scarcrux/commandem/internal/operation"
	"github.com/Scarcrux/commandem/internal/registry"
	"github.com/Scarcrux/commandem/internal/roadmap"
	"github.com/Scarcrux/commandem/internal/sessiongraph"
)

// Step names how far a Mission's real work has gotten. Steps are computed
// independently from their own evidence (see Derive), not forced to be
// monotonic, so a gap -- e.g. Land evidence with no Build evidence at all
// -- is possible and is itself information surfaced via Result.Why/Reasons,
// never silently hidden by assuming the earlier steps must also hold.
const (
	StepShape  = "shape"
	StepBuild  = "build"
	StepVerify = "verify"
	StepLand   = "land"
	StepDone   = "done"
)

// Steps lists every Step in display order. Also what contract/vocab.json's
// mission_steps array is asserted against (cmd/commandem/contract_test.go).
func Steps() []string {
	return []string{StepShape, StepBuild, StepVerify, StepLand, StepDone}
}

// Index returns step's 0-based position in display order. An unrecognized
// value sorts PAST Done (len(Steps())) rather than at Shape, so a drifted
// or future-schema value never visually under-ranks relative to real work.
func Index(step string) int {
	for i, s := range Steps() {
		if s == step {
			return i
		}
	}
	return len(Steps())
}

// Trust is the quiet, progressive-disclosure glyph vocabulary: the ALWAYS
// visible signal is the shape+color TrustGlyph derives from one of these
// (Swift-side; see docs/design-mission-phase-trust.md). Six values, not the
// five the design doc opened with -- Ungated was added by the owner's
// resolved decision 4 so "nobody ever attached a gate" renders distinctly,
// quietly, from "a gate/test ran and could not establish anything" (amber).
const (
	TrustVerified         = "verified"
	TrustUnverified       = "unverified"
	TrustIntegrityWarning = "integrity_warning"
	TrustFailed           = "failed"
	TrustUngated          = "ungated"
	TrustUnknown          = "unknown"
	// TrustLegacy is a 2026-10-21 DESIGN AMENDMENT beyond the design doc's
	// resolved decisions, proposed in response to a coordinator real-
	// output review: on this repo, 735 of 888 Missions (the overwhelming
	// majority of every "done" Mission) rendered the alarming
	// declared-done-unevidenced "unverified" mark, because they completed
	// before this project's commits carried ANY Mission-trailer
	// convention at all. TrustLegacy is the quiet counterpart: a done
	// Mission whose own evidence (its comments' timestamps, or the
	// absence of any at all) predates the EARLIEST commit in the
	// project's own history that carries a valid `Mission: m-xxxxxxxx`
	// trailer is marked `legacy`, not `unverified` -- the mismatch this
	// design flags is "declared done RECENTLY with no evidence", not
	// "declared done before evidence-tracking existed". `unverified`
	// stays reserved for a done Mission whose own activity postdates that
	// cutoff and STILL has no Land evidence -- the genuinely suspicious
	// case. Pending owner confirmation like every other value here; see
	// docs/design-mission-phase-trust.md's vocabulary table for the
	// full rationale.
	TrustLegacy = "legacy"
)

// Trusts lists every Trust value. Asserted against contract/vocab.json's
// mission_trust array.
func Trusts() []string {
	return []string{TrustVerified, TrustUnverified, TrustIntegrityWarning, TrustFailed, TrustUngated, TrustUnknown, TrustLegacy}
}

// Source names WHAT established a Verify-level Trust, so the hover
// card/context menu can always say "verified by project tests" vs.
// "verified by outcome gate" rather than collapsing them (owner decision 2,
// docs/design-mission-phase-trust.md "Owner decisions, resolved").
const (
	SourceGate         = "gate"
	SourceProjectTests = "project_tests"
	SourceNone         = "none"
)

// Sources lists every Source value. Asserted against contract/vocab.json's
// mission_verify_sources array.
func Sources() []string {
	return []string{SourceGate, SourceProjectTests, SourceNone}
}

// LandInfo is one Mission's precomputed Land-step evidence: whether a
// commit on the project's default branch carries this Mission's trailer,
// and which commit. Gathered separately (LandEvidence/LandEvidenceSet,
// both subprocess-touching) and injected via Input so Derive stays pure.
type LandInfo struct {
	Landed bool
	SHA    string
}

// Result is the derived step/trust for one Mission. Additive JSON shape
// per the state-file-evolution doctrine: never rename, add fields only.
type Result struct {
	Step      string `json:"step"`       // shape|build|verify|land|done
	StepIndex int    `json:"step_index"` // 0-4, for a progress bar without string comparison
	Trust     string `json:"trust"`      // verified|unverified|integrity_warning|failed|ungated|unknown
	Source    string `json:"source"`     // gate|project_tests|none -- what established Trust==verified
	// Why is the one-line, self-describing cause for Step+Trust (the
	// hover-card headline before the full Reasons list). Always non-empty.
	Why     string   `json:"why"`
	Reasons []string `json:"reasons,omitempty"`

	RunRef     string `json:"run_ref,omitempty"`
	ReceiptRef string `json:"receipt_ref,omitempty"`
	LandedSHA  string `json:"landed_sha,omitempty"`

	// GateResult is the full evidence for the hover card/context menu
	// (claims, limitations, evidence refs) -- never rendered always-visible
	// per the progressive-disclosure render doctrine.
	GateResult *gatecontract.GateResult `json:"gate_result,omitempty"`
}

// Input is everything Derive needs for ONE Mission. Runs/Receipts/Anchors
// are a PROJECT's full lists, not pre-filtered to this Mission -- Derive
// does its own matching, so a caller gathers each evidence source ONCE per
// project and calls Derive once per Mission against the same lists (the
// batching discipline this package's own LandEvidenceSet uses for the git
// probe, generalized to every evidence source).
//
// LaneByMission is pre-indexed by the caller: one pass over every loaded
// operation.Lane across every operation, keyed by the lane's own
// MissionRef string. Doing that indexing once per project (not once per
// Mission) is what keeps a fleet-wide roadmap render from re-scanning every
// operation's every lane for every one of a project's Missions.
// VerdictByMission is the corresponding stage-local lane/verdict join,
// gathered once from those same operations by VerdictIndex.
type Input struct {
	Project          registry.ProjectConfig
	Mission          registry.Mission
	Runs             []agents.AgentRun
	Receipts         []agents.Receipt
	Anchors          []sessiongraph.Anchor
	LaneByMission    map[string][]operation.Lane
	VerdictByMission map[string][]LaneVerdictEvidence
	Land             LandInfo
	// EarliestTrailerAt is the earliest commit (anywhere in the project's
	// scanned history) carrying a valid `Mission: m-xxxxxxxx` trailer --
	// the repo-wide cutoff the declared-done override uses to tell a
	// Mission that predates the evidence convention (TrustLegacy) from
	// one that doesn't (TrustUnverified). Zero means the project's
	// history carries no m-id trailer at all, so EVERY done-without-Land
	// Mission is treated as legacy (never fair to call "recently declared
	// done without evidence" when the convention itself has never been
	// used in this project).
	EarliestTrailerAt time.Time
}

// evidence is the intermediate tally gatherEvidence builds by scanning
// Input's lists once; Derive turns it into a Result.
type evidence struct {
	buildHeld    bool
	verifyHeld   bool
	verifySource string
	// unapproved: a check passed but nobody approved it (verifier outcome
	// passed_unapproved). Reaches Verify, reads unverified, never verified.
	unapproved       bool
	integrityProblem bool
	genuineFailure   bool
	runRef           string
	receiptRef       string
	gate             *gatecontract.GateResult
	reasons          []string
}

// anchoredRef resolves a run/receipt's effective MissionRef: its own direct
// field first (Mission m-fed79cd3's additive AgentRun.MissionRef/
// Receipt.MissionRef), falling back to a sessiongraph.Anchor keyed by the
// same (project, session) pair for older/anchor-only links.
func anchoredRef(anchors []sessiongraph.Anchor, direct, project, session string) string {
	if direct != "" {
		return direct
	}
	if session == "" {
		return ""
	}
	for _, a := range anchors {
		if a.Project == project && a.Session == session && a.MissionRef != "" {
			return a.MissionRef
		}
	}
	return ""
}

// applyReceiptEvidence folds one matching receipt's verification evidence
// into ev. Priority within a single receipt (gate > vacuous/tampered >
// graded project-test result) matches the design doc's own ordering: a
// receipt normally carries only one verification path, but when more than
// one signal is present the strongest/most specific wins for THAT receipt.
// Across receipts, gatherEvidence accumulates with OR semantics (the
// highest step/trust ANY linked receipt establishes wins) -- a Mission's
// derived trust reflects the best evidence it ever earned, matching "the
// highest step whose evidence condition holds."
func applyReceiptEvidence(ev *evidence, rec agents.Receipt) {
	switch {
	case rec.Gate != nil:
		if ev.gate == nil {
			ev.gate = rec.Gate
		}
		switch rec.Gate.Status {
		case gatecontract.ResultPassed:
			ev.verifyHeld = true
			if ev.verifySource == "" {
				ev.verifySource = SourceGate
			}
			ev.reasons = append(ev.reasons, "outcome gate passed")
		case gatecontract.ResultRejected:
			ev.genuineFailure = true
			ev.reasons = append(ev.reasons, "outcome gate rejected")
		case gatecontract.ResultVacuous, gatecontract.ResultTampered,
			gatecontract.ResultInconclusive, gatecontract.ResultInfrastructureError:
			ev.integrityProblem = true
			ev.reasons = append(ev.reasons, fmt.Sprintf("outcome gate %s", rec.Gate.Status))
		}
	case rec.VacuousVerify || rec.TestsRestored > 0:
		// The --verify gate accepted the run on an empty diff, or a test file
		// was reverted before grading: a check ran but proves nothing (the
		// 2026-09-05 fan-out incident this field exists to catch). This is
		// evidence of a PROBLEM WITH THE EVIDENCE, not necessarily the work --
		// never conflated with a genuine failure.
		ev.integrityProblem = true
		ev.reasons = append(ev.reasons, "project-test evidence is vacuous or tampered")
	case rec.Graded == "pass":
		// A non-vacuous passing project test: owner decision 2 (docs/
		// design-mission-phase-trust.md) -- advances to Verify the same as a
		// passed outcome gate, source distinguished so the hover never hides
		// which kind of evidence it was.
		ev.verifyHeld = true
		if ev.verifySource == "" {
			ev.verifySource = SourceProjectTests
		}
		ev.reasons = append(ev.reasons, "project tests passed")
	case rec.Graded == "fail":
		ev.genuineFailure = true
		ev.reasons = append(ev.reasons, "project tests failed")
	}
}

// operationVerdictProblem checks the recorded integrator's admission facts,
// not a new evaluation or an authorization to merge. Historical preflight
// freshness and the current filesystem cannot invalidate a past evaluation.
// Do not apply ValidateResult here: Evaluate copies declared check EvidenceIDs
// even when no artifact Evidence row exists (command checks and absent
// baseline artifacts are normal examples). Nor must all claims pass under
// AggregateAny. The integrator's typed overall statuses retain that policy.
// verdictOutcome returns the accepted verifier outcome a lane verdict reason
// is tagged with ("verified" or "passed_unapproved"), or "" for any other
// reason. Refused, tampered, could-not-run and not-discriminating reasons
// carry a legacy prefix and stay problems.
func verdictOutcome(reason string) string {
	for _, o := range []string{"verified", "passed_unapproved"} {
		if strings.HasPrefix(reason, o+": ") && strings.HasSuffix(reason, "(verifier outcome: "+o+")") {
			return o
		}
	}
	return ""
}

func operationVerdictProblem(item LaneVerdictEvidence, project, missionRef string) string {
	lane, verdict := item.Lane, item.Verdict
	if item.Ambiguous {
		return "multiple integration verdicts name the same lane"
	}
	if item.OperationSchema > operation.CurrentSchemaVersion {
		return "operation schema is newer than this reader understands"
	}
	ref, ok := roadmap.ParseRef(lane.MissionRef)
	if !ok || ref.ID == "" || ref.String() != lane.MissionRef || lane.MissionRef != missionRef || lane.Project != project || ref.Project != lane.Project {
		return "lane does not name this exact durable project Mission"
	}
	if lane.ID == "" || verdict.LaneID != lane.ID {
		return "verdict does not name its bound lane"
	}
	contract := lane.GateContract
	if contract == nil {
		return "no frozen Mission outcome gate is bound to the recorded verdict"
	}
	if contract.SchemaVersion != gatecontract.SchemaVersion || contract.Revision == "" || len(gatecontract.ValidateContract(*contract)) != 0 {
		return "frozen Mission outcome gate is invalid or has an unsupported schema"
	}
	if contract.Project != project || (contract.MissionRef != "" && contract.MissionRef != missionRef) || (contract.MissionRef == "" && contract.ID != ref.ID) {
		return "frozen outcome gate does not match the lane's Mission"
	}
	// A reason that only names an accepted verifier outcome is information,
	// not a refusal (verified, or passed_unapproved per owner decision).
	informational := verdict.Eligible && verdictOutcome(verdict.Reason) != ""
	if !verdict.Eligible || !verdict.BaseFailed || !verdict.BranchPassed || (strings.TrimSpace(verdict.Reason) != "" && !informational) {
		if verdict.Reason != "" {
			return "integrator refused the gate evidence: " + verdict.Reason
		}
		return "integrator did not record an eligible, baseline-rejected and branch-passed gate"
	}
	for _, result := range []*gatecontract.GateResult{verdict.BaseGate, verdict.BranchGate} {
		if result == nil {
			return "typed baseline or branch outcome gate evidence is missing"
		}
		if result.Format != gatecontract.ResultFormat || result.SchemaVersion != gatecontract.SchemaVersion || result.Legacy != nil {
			return "outcome gate result is not a supported modern result"
		}
		if result.ContractID != contract.ID || result.ContractRevision != contract.Revision || result.Aggregation != contract.Aggregation {
			return "outcome gate result does not match the frozen contract ID, revision and aggregation"
		}
		if problem := operationResultProblem(result, contract); problem != "" {
			return problem
		}
	}
	if verdict.BaseGate.Status != gatecontract.ResultRejected || verdict.BranchGate.Status != gatecontract.ResultPassed {
		return fmt.Sprintf("outcome gate must reject baseline and pass branch (recorded %s / %s)", verdict.BaseGate.Status, verdict.BranchGate.Status)
	}
	return ""
}

// operationResultProblem checks invariants of Evaluate's recorded output,
// without demanding an artifact row for each declared observation reference.
// Claims/checks bind to the frozen definition and their recorded statuses must
// aggregate as Evaluate does. This cannot authenticate bytes or establish that
// a command really ran; it prevents contradictory records from granting proof.
func operationResultProblem(result *gatecontract.GateResult, contract *gatecontract.GateContract) string {
	if len(result.Claims) != len(contract.Claims) || len(result.ProtectedInputs) != len(contract.ProtectedInputs) {
		return "outcome gate result is missing or adds frozen claims or protected inputs"
	}
	passed, failure := 0, gatecontract.ResultRejected
	for i, claim := range result.Claims {
		definition := contract.Claims[i]
		if claim.ClaimID != definition.ID || claim.Statement != definition.Statement || len(claim.Checks) != len(definition.Checks) {
			return "outcome gate claim does not match its frozen definition"
		}
		claimStatus := gatecontract.ResultPassed
		for j, check := range claim.Checks {
			authored := definition.Checks[j]
			hash, err := authored.Hash()
			if err != nil || check.CheckID != authored.ID || check.CheckHash != hash || !slices.Equal(check.EvidenceIDs, authored.EvidenceIDs) {
				return "outcome gate check does not match its frozen ID, hash and evidence references"
			}
			switch check.Status {
			case gatecontract.ResultPassed, gatecontract.ResultRejected, gatecontract.ResultInfrastructureError, gatecontract.ResultInconclusive:
			default:
				return "outcome gate check has a status the evaluator cannot produce"
			}
			switch authored.Kind {
			case gatecontract.CheckCommand, gatecontract.CheckTest:
				if check.Status == gatecontract.ResultInconclusive {
					return "executable outcome gate check has an impossible status"
				}
				// ExitCode is optional on stored results. Check a recorded
				// observation for contradictions without requiring historical
				// records to have retained that observation.
				if check.ExitCode != nil && check.Status != gatecontract.ResultInfrastructureError {
					want := 0
					if authored.Expected.ExitCode != nil {
						want = *authored.Expected.ExitCode
					}
					if (check.Status == gatecontract.ResultPassed) != (*check.ExitCode == want) {
						return "outcome gate check status contradicts its recorded exit code"
					}
				}
			case gatecontract.CheckManualReview:
				if check.Status != gatecontract.ResultInconclusive {
					return "manual outcome gate check did not record required review"
				}
			case gatecontract.CheckArtifact:
				if check.Status == gatecontract.ResultInconclusive {
					return "artifact outcome gate check has an impossible status"
				}
			case gatecontract.CheckDiff:
				if check.Status != gatecontract.ResultPassed && check.Status != gatecontract.ResultRejected {
					return "diff outcome gate check has an impossible status"
				}
			}
			if claimStatus == gatecontract.ResultPassed && check.Status != gatecontract.ResultPassed {
				claimStatus = check.Status
			}
		}
		if claim.Status != claimStatus {
			return "outcome gate claim status contradicts its recorded checks"
		}
		if claimStatus == gatecontract.ResultPassed {
			passed++
		} else if claimStatus == gatecontract.ResultInfrastructureError {
			failure = gatecontract.ResultInfrastructureError
		} else if claimStatus == gatecontract.ResultInconclusive && failure != gatecontract.ResultInfrastructureError {
			failure = gatecontract.ResultInconclusive
		}
	}
	status := gatecontract.ResultPassed
	switch contract.Aggregation {
	case gatecontract.AggregateAny:
		if passed == 0 {
			status = failure
		}
	case gatecontract.AggregateManualReview:
		status = gatecontract.ResultInconclusive
	default:
		if passed != len(result.Claims) {
			status = failure
		}
	}
	for i, input := range result.ProtectedInputs {
		definition := contract.ProtectedInputs[i]
		if input.Kind != definition.Kind || input.Path != definition.Path || input.ExpectedSHA256 != definition.SHA256 {
			return "outcome gate protected input does not match its frozen definition"
		}
		switch input.Status {
		case gatecontract.InputUnchanged:
		case gatecontract.InputChanged, gatecontract.InputMissing:
			status = gatecontract.ResultTampered
		default:
			return "outcome gate protected input has an unknown status"
		}
	}
	// Evaluate alone applies the unchanged-worktree vacuous override. The
	// eligible baseline/branch pair is checked separately; allow that status
	// here only when the unmodified aggregate would otherwise have passed.
	if result.Status == gatecontract.ResultVacuous && status == gatecontract.ResultPassed {
		return ""
	}
	if result.Status != status {
		return "outcome gate status contradicts its recorded claims or protected inputs"
	}
	return ""
}

func gatherEvidence(in Input, refStr string) evidence {
	var ev evidence

	for _, run := range in.Runs {
		if anchoredRef(in.Anchors, run.MissionRef, run.Project, run.SessionID) != refStr {
			continue
		}
		ev.buildHeld = true
		if ev.runRef == "" {
			ev.runRef = run.RunID
		}
	}

	for i := range in.Receipts {
		rec := in.Receipts[i]
		if anchoredRef(in.Anchors, rec.MissionRef, rec.Project, rec.SessionID) != refStr {
			continue
		}
		ev.buildHeld = true
		if ev.receiptRef == "" && rec.RunID != "" {
			ev.receiptRef = rec.RunID
		}
		applyReceiptEvidence(&ev, rec)
	}

	for _, lane := range in.LaneByMission[refStr] {
		ev.buildHeld = true
		if ev.runRef == "" {
			ev.runRef = lane.RunID
		}
		// The authored definition alone is not a run result. Only the
		// separately joined integration verdict below can establish Verify.
		if lane.State == operation.LaneIntegrated && lane.Branch != "" {
			ev.reasons = append(ev.reasons, "op lane integrated (landed via "+lane.Branch+")")
		}
	}
	for _, item := range in.VerdictByMission[refStr] {
		ev.buildHeld = true
		if ev.runRef == "" {
			ev.runRef = item.Lane.RunID
		}
		context := fmt.Sprintf("op %s stage %d lane %s", item.OperationID, item.StageIndex, item.Lane.ID)
		if problem := operationVerdictProblem(item, in.Project.Name, refStr); problem != "" {
			ev.integrityProblem = true
			ev.reasons = append(ev.reasons, context+": "+problem)
			if ev.gate == nil {
				ev.gate = item.Verdict.BranchGate
			}
			continue
		}
		if verdictOutcome(item.Verdict.Reason) == "passed_unapproved" {
			ev.unapproved = true
			ev.gate = item.Verdict.BranchGate
			ev.reasons = append(ev.reasons, context+": passed a check nobody approved")
			continue
		}
		ev.verifyHeld = true
		ev.verifySource = SourceGate
		ev.gate = item.Verdict.BranchGate
		ev.reasons = append(ev.reasons, context+": outcome gate rejected unchanged baseline and passed lane branch")
	}

	return ev
}

// missionPredatesEvidenceConvention reports whether m's own activity
// gives no reason to expect Land/run evidence to exist, relative to
// earliestTrailerAt (the project's own earliest Mission-trailer commit --
// see Input.EarliestTrailerAt). Used only for a done, unlanded Mission to
// choose between the quiet TrustLegacy and the alarming TrustUnverified.
//
//   - A project with NO trailer convention at all (earliestTrailerAt
//     zero) can never fairly call ANY Mission "recently declared done
//     without evidence" -- always legacy.
//   - A Mission with no comments at all has no timestamp evidence to
//     judge by ("or have no linkage data at all", per the coordinator's
//     2026-10-21 review) -- defaults to legacy rather than guessing.
//   - Otherwise, compare the Mission's OWN most recent recorded activity
//     (its last comment's timestamp -- comments are append-only, so the
//     last one is the latest) against the cutoff: activity entirely
//     BEFORE the convention existed is legacy; activity AT OR AFTER it
//     with still no Land evidence is the genuine, recent mismatch.
func missionPredatesEvidenceConvention(m registry.Mission, earliestTrailerAt time.Time) bool {
	if earliestTrailerAt.IsZero() {
		return true
	}
	if len(m.Comments) == 0 {
		return true
	}
	last := m.Comments[len(m.Comments)-1].At
	t, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return true
	}
	return t.Before(earliestTrailerAt)
}

// why renders the one-line, self-describing headline for a Result -- the
// hover card's first sentence, per CLAUDE.md's causal-design directive
// ("self-describing output: telemetry, errors, and surfaces should state
// their own cause"). Order matters: the declared-done-unevidenced override
// and genuine problems are named before the quiet, common "ungated" case.
func why(r Result) string {
	switch {
	case r.Step == StepDone:
		return "landed on the default branch and marked done"
	case r.Trust == TrustLegacy:
		return "marked done before this project tracked Missions in commit trailers -- no evidence is expected"
	case r.Trust == TrustUnverified:
		return "marked done, but no commit or merged lane names this Mission yet"
	case r.Trust == TrustVerified && r.Source == SourceGate:
		return "verified by outcome gate"
	case r.Trust == TrustVerified && r.Source == SourceProjectTests:
		return "verified by project tests"
	case r.Trust == TrustIntegrityWarning:
		return "an evaluation ran but could not establish anything trustworthy (vacuous, tampered, or inconclusive)"
	case r.Trust == TrustFailed:
		return "evaluated and found wanting"
	case r.Step == StepLand:
		return "landed on the default branch, but no linked run or receipt was ever evaluated"
	case r.Trust == TrustUngated:
		return "work was attempted, but no outcome gate or project test has evaluated it yet"
	default:
		return "no work has been attempted under this Mission yet"
	}
}

// Derive computes one Mission's step/trust from already-gathered evidence.
// Pure: no I/O, safe to call for every Mission on every render.
func Derive(in Input) Result {
	refStr := roadmap.MissionRef{Project: in.Project.Name, ID: in.Mission.Id}.String()
	ev := gatherEvidence(in, refStr)

	r := Result{Source: SourceNone}
	switch {
	case ev.verifyHeld || ev.unapproved:
		r.Step = StepVerify
	case ev.buildHeld:
		r.Step = StepBuild
	default:
		r.Step = StepShape
	}
	if in.Land.Landed {
		r.Step = StepLand
		r.LandedSHA = in.Land.SHA
	}
	if in.Mission.Status == "done" && in.Land.Landed {
		r.Step = StepDone
	}
	r.StepIndex = Index(r.Step)

	switch {
	case ev.verifyHeld:
		r.Trust = TrustVerified
		r.Source = ev.verifySource
	case ev.integrityProblem:
		r.Trust = TrustIntegrityWarning
	case ev.genuineFailure:
		r.Trust = TrustFailed
	case ev.unapproved:
		r.Trust = TrustUnverified
		r.Source = SourceGate
	case ev.buildHeld || in.Land.Landed:
		// Owner decision 4 (docs/design-mission-phase-trust.md): Ungated
		// applies whenever SOME evidence exists -- a run/receipt/lane
		// (Build) OR a landed commit -- but neither a gate nor a passing
		// non-vacuous project test ever evaluated it. It is NOT
		// conditioned on "a run specifically": a Mission can reach Land
		// purely via its git trailer with no run ever dispatched (a
		// hand-authored commit, or one from before AgentRun.MissionRef
		// existed), and that is still "something happened, nothing
		// evaluated it" -- the same quiet, unremarkable signal, not
		// TrustUnknown's "nothing is known at all." Fixed 2026-10-21
		// (coordinator review): this case previously fell through to
		// TrustUnknown whenever only Land evidence existed.
		r.Trust = TrustUngated
	default:
		r.Trust = TrustUnknown
	}
	// The declared-done-unevidenced gap (docs/design-mission-phase-trust.md
	// "Honest gaps"): a human-marked-done Mission with no Land evidence is
	// the ONE case the step track and the trust glyph are meant to visibly
	// diverge on purpose. This overrides whatever Trust the raw evidence
	// computed above -- the mismatch itself is the signal worth surfacing,
	// and the underlying evidence (if any) stays available via Reasons/
	// GateResult for the hover card.
	//
	// TrustLegacy vs TrustUnverified (2026-10-21 design amendment, see
	// TrustLegacy's doc comment): a Mission whose own activity predates
	// this project's EARLIEST Mission-trailer commit (or that carries no
	// timestamped activity at all) gets the quiet TrustLegacy instead --
	// it is unfair to call a pre-convention completion "unverified" when
	// the evidence convention itself did not exist yet.
	if in.Mission.Status == "done" && !in.Land.Landed {
		if missionPredatesEvidenceConvention(in.Mission, in.EarliestTrailerAt) {
			r.Trust = TrustLegacy
		} else {
			r.Trust = TrustUnverified
		}
		r.Source = SourceNone
	}

	r.RunRef = ev.runRef
	r.ReceiptRef = ev.receiptRef
	r.GateResult = ev.gate
	r.Reasons = ev.reasons
	r.Why = why(r)
	return r
}
