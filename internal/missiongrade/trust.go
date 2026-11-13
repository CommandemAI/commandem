package missiongrade

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/verifier"
)

// This file is the ONE rule that decides the trust word shown for a Mission's
// evidence. The Mission card (internal/missionstep) calls it; nothing else may
// decide verified for a card.
//
// Trigger: a release-readiness audit (2026-11-13) found verified meant three
// things on main. Evidence: the card gave its verified to any passed receipt
// gate or project-test pass, with no base arm and no approval, while the
// verifier called the same evidence passed_unapproved at best. Mechanism: the
// card had its own rule and this package had no production caller.
//
// The rule (owner decision 2026-11-13, their selected option verbatim:
// "Verified = fails on base, passes on work; approval optional"): verified is
// produced for a discriminating pass, which means the check was seen to fail
// on the unchanged base and pass on the work. Approval of the check is an
// optional stronger mark on the same state (TrustResult.Approved, label
// "Verified by an approved check") and never gates the word. A check that
// passed with no base arm is "check passed, not shown to discriminate".
//
// This reverses the rule commit 5840a23ef shipped on this branch, which
// required approval and read an unapproved discriminating pass as unverified
// (spec 11 VR5, spec 14 section 1.2 rule 3). The verifier's own outcome names
// are frozen wire values and did not change: its passed_unapproved is still
// emitted, and is mapped here to verified without the approved mark.

// TrustState is the named state behind the trust word (closed vocabulary,
// contract/vocab.json mission_trust_states).
type TrustState string

const (
	// TrustStateVerified: the check failed on the unchanged base and passed
	// on the work. Approved or not.
	TrustStateVerified TrustState = TrustState(verifier.Verified)
	// TrustStateCheckPassedUnproven: a check passed, but no base arm ran, so
	// nothing shows the check can fail.
	TrustStateCheckPassedUnproven TrustState = "check_passed_unproven"
	TrustStateTampered            TrustState = "tampered"
	TrustStateCouldNotRun         TrustState = "could_not_run"
	// TrustStateRecordUntrusted: the stored verdict contradicts itself or does
	// not bind to this Mission, so it proves nothing either way.
	TrustStateRecordUntrusted   TrustState = "record_untrusted"
	TrustStateNoCheck           TrustState = "no_check"
	TrustStateNotDiscriminating TrustState = "not_discriminating"
	TrustStateNeedsPerson       TrustState = "needs_person"
	TrustStateFailed            TrustState = "failed"
	// TrustStateClaimed: work names this Mission and no check evaluated it.
	TrustStateClaimed TrustState = "claimed"
	// TrustStateDeclaredDone: status is done and nothing on trunk names it.
	TrustStateDeclaredDone TrustState = "declared_done"
	TrustStateLegacy       TrustState = "legacy"
	TrustStateUnknown      TrustState = "unknown"
)

// AllTrustStates lists every state in the order of contract/vocab.json.
func AllTrustStates() []string {
	return []string{string(TrustStateVerified), string(TrustStateCheckPassedUnproven),
		string(TrustStateTampered), string(TrustStateCouldNotRun), string(TrustStateRecordUntrusted),
		string(TrustStateNoCheck), string(TrustStateNotDiscriminating), string(TrustStateNeedsPerson),
		string(TrustStateFailed), string(TrustStateClaimed), string(TrustStateDeclaredDone),
		string(TrustStateLegacy), string(TrustStateUnknown)}
}

// The card words (contract/vocab.json mission_trust). These are the existing
// wire values of the card's `trust` field; internal/missionstep re-exports
// them. No value is added or renamed here.
const (
	// CardVerified is spelled through the verifier's outcome so this package
	// never holds the bare legacy string (TestNoGradeFromLegacyVerdict).
	CardVerified         = string(verifier.Verified)
	CardUnverified       = "unverified"
	CardIntegrityWarning = "integrity_warning"
	CardFailed           = "failed"
	CardUngated          = "ungated"
	CardUnknown          = "unknown"
	CardLegacy           = "legacy"
)

// FindingKind names which kind of check a finding came from.
type FindingKind string

const (
	FindingOutcomeGate  FindingKind = "outcome_gate"
	FindingProjectTests FindingKind = "project_tests"
)

// Observed is what a record with NO verifier outcome says happened on the
// work arm (a receipt's gate result or project-test grade).
type Observed string

const (
	ObservedPassed       Observed = "passed"
	ObservedFailed       Observed = "failed"
	ObservedVacuous      Observed = "vacuous"
	ObservedTampered     Observed = "tampered"
	ObservedCouldNotRun  Observed = "could_not_run"
	ObservedInconclusive Observed = "inconclusive"
)

// Finding is one check result linked to a Mission, already read by the caller.
type Finding struct {
	Kind FindingKind
	// Check names the check ("mission-outcome@sha256:ab12", "check_command").
	Check string
	// Run names the run or lane the check ran for.
	Run string
	// Outcome is the verifier's outcome for this attempt. Empty means no
	// verifier outcome is recorded; Observed then says what the record shows.
	Outcome  verifier.Outcome
	Observed Observed
	// BaseRejected: a base arm ran and the check failed on it for a
	// behavioural reason (the check was seen red on the unchanged project).
	BaseRejected bool
	// At is when the check result was recorded. Zero means not recorded. It
	// only orders a problem against a verified result (laterProblem).
	At time.Time
	// BaseRef and WorkRef name what each arm ran on (a short commit id or a
	// branch), when the record carries it. Empty reads "commit not recorded".
	BaseRef string
	WorkRef string
	// ApprovalConfirmed: the check's approval carries a proof that verifies.
	// Always false until owner proof ships.
	ApprovalConfirmed bool
	// Untrusted is non-empty when the stored record contradicts itself or is
	// not bound to this Mission. It names the problem in plain words.
	Untrusted string
	// Detail is an optional short note appended to the "how it is known" text.
	Detail string
}

// TrustInput is everything the rule reads. No field is a store or a clock.
type TrustInput struct {
	Findings []Finding
	// Attempted: a run, receipt, lane or landed commit names the Mission.
	// AttemptRef says which, in plain words ("run r-1", "commit 1a2b3c4").
	Attempted  bool
	AttemptRef string
	// DeclaredDone: status is done and no commit on trunk names the Mission.
	DeclaredDone bool
	// PredatesTracking: the Mission's own activity predates the project's
	// first Mission trailer, so no evidence is expected.
	PredatesTracking bool
}

// TrustResult is the rule's answer.
type TrustResult struct {
	State TrustState
	// Card is the existing card word for State (mission_trust).
	Card string
	// Label is the short plain-words name of State. Go renders it; a client
	// shows it as given.
	Label string
	// KnownBy says how the state is known: which check, which run, which arm.
	// Never empty.
	KnownBy string
	// Approved is the optional stronger mark on a verified state: the check
	// that discriminated was also approved (verifier outcome verified). It is
	// never true for another state and never gates the word.
	Approved bool
	// Finding is the check result that decided State, nil when none did.
	Finding *Finding
}

// findingOrder is the precedence across findings: the first state here that
// any finding has decides the card. A verified attempt wins; then problems
// with the evidence, then a real failure, then the weaker passes. A weaker
// pass never hides a problem.
// One exception lives in laterProblem: a tampered, untrusted or failed result
// newer than the verified one overrides it.
var findingOrder = []TrustState{
	TrustStateVerified,
	TrustStateTampered, TrustStateCouldNotRun, TrustStateRecordUntrusted, TrustStateNoCheck,
	TrustStateNotDiscriminating, TrustStateNeedsPerson,
	TrustStateFailed,
	TrustStateCheckPassedUnproven,
}

// FindingState is the state one finding supports on its own.
func FindingState(f Finding) TrustState {
	if f.Untrusted != "" {
		// A refused or contradictory record can lower trust under the
		// verifier's own word; it can never raise it.
		switch f.Outcome {
		case verifier.Tampered:
			return TrustStateTampered
		case verifier.CouldNotRun:
			return TrustStateCouldNotRun
		case verifier.NoCheck:
			return TrustStateNoCheck
		case verifier.Failed:
			return TrustStateFailed
		case verifier.NotDiscriminating:
			return TrustStateNotDiscriminating
		case verifier.NeedsPerson:
			return TrustStateNeedsPerson
		}
		return TrustStateRecordUntrusted
	}
	switch f.Outcome {
	case verifier.Verified, verifier.PassedUnapproved:
		// Both verifier outcomes mean fails-first held: red on the base,
		// green on the work. They differ only in approval, which is a mark
		// (findingApproved), not a gate. Without the base arm on record the
		// outcome word alone proves nothing.
		if f.BaseRejected {
			return TrustStateVerified
		}
		return TrustStateRecordUntrusted
	case verifier.Tampered:
		return TrustStateTampered
	case verifier.CouldNotRun:
		return TrustStateCouldNotRun
	case verifier.NoCheck:
		return TrustStateNoCheck
	case verifier.Failed:
		return TrustStateFailed
	case verifier.NotDiscriminating:
		return TrustStateNotDiscriminating
	case verifier.NeedsPerson:
		return TrustStateNeedsPerson
	case "":
	default:
		return TrustStateRecordUntrusted
	}
	// No verifier outcome: the record alone.
	switch f.Observed {
	case ObservedPassed:
		if f.BaseRejected {
			// Both arms are on record (red on the base, green on the work)
			// with no verifier outcome tag: the record is itself the
			// discriminating evidence.
			return TrustStateVerified
		}
		return TrustStateCheckPassedUnproven
	case ObservedFailed:
		return TrustStateFailed
	case ObservedVacuous:
		return TrustStateNotDiscriminating
	case ObservedTampered:
		return TrustStateTampered
	case ObservedCouldNotRun:
		return TrustStateCouldNotRun
	case ObservedInconclusive:
		return TrustStateNeedsPerson
	}
	return TrustStateRecordUntrusted
}

// CardWord maps a state to the existing card word. Only TrustStateVerified
// maps to verified.
func CardWord(s TrustState) string {
	switch s {
	case TrustStateVerified:
		return CardVerified
	case TrustStateCheckPassedUnproven, TrustStateDeclaredDone:
		return CardUnverified
	case TrustStateTampered, TrustStateCouldNotRun, TrustStateRecordUntrusted, TrustStateNoCheck,
		TrustStateNotDiscriminating, TrustStateNeedsPerson:
		return CardIntegrityWarning
	case TrustStateFailed:
		return CardFailed
	case TrustStateClaimed:
		return CardUngated
	case TrustStateLegacy:
		return CardLegacy
	}
	return CardUnknown
}

// TrustStrength orders the states that say something FOR the work: verified,
// then check_passed_unproven, then claimed. Every
// other state is 0. A client may use it to place a state; it grants nothing.
func TrustStrength(s TrustState) int {
	switch s {
	case TrustStateVerified:
		return 3
	case TrustStateCheckPassedUnproven:
		return 2
	case TrustStateClaimed:
		return 1
	}
	return 0
}

// TrustLabel is the short plain-words name of a state. approved only changes
// the verified label.
func TrustLabel(s TrustState, approved bool) string {
	switch s {
	case TrustStateVerified:
		if approved {
			return "Verified by an approved check"
		}
		return "Verified by check"
	case TrustStateCheckPassedUnproven:
		return "Check passed, not shown to discriminate"
	case TrustStateTampered:
		return "Check was tampered with"
	case TrustStateCouldNotRun:
		return "Check could not run"
	case TrustStateRecordUntrusted:
		return "Check record cannot be trusted"
	case TrustStateNoCheck:
		return "No check of its own"
	case TrustStateNotDiscriminating:
		return "Check cannot tell done from not done"
	case TrustStateNeedsPerson:
		return "Check needs a person"
	case TrustStateFailed:
		return "Check failed"
	case TrustStateClaimed:
		return "Claimed, not checked"
	case TrustStateDeclaredDone:
		return "Marked done, no evidence"
	case TrustStateLegacy:
		return "Predates tracking"
	}
	return "No record"
}

func findingSubject(f Finding) string {
	check := "a check"
	switch f.Kind {
	case FindingOutcomeGate:
		check = "outcome gate"
	case FindingProjectTests:
		check = "project tests"
	}
	if f.Check != "" {
		check += " " + f.Check
	}
	run := f.Run
	if run == "" {
		run = "run not recorded"
	}
	return check + ", " + run
}

func findingKnownBy(s TrustState, f Finding) string {
	var how string
	switch s {
	case TrustStateVerified:
		how = "failed on base " + armRef(f.BaseRef) + ", passed on work " + armRef(f.WorkRef) + ", check " + checkRef(f.Check)
		switch {
		case findingApproved(f) && f.ApprovalConfirmed:
			how += "; the check is approved"
		case findingApproved(f):
			how += "; the check is approved (approval not confirmed)"
		default:
			how += "; the check is not approved (approval is optional)"
		}
		if f.Outcome == "" {
			how += " (no verifier outcome is recorded; the stored result records both arms)"
		}
	case TrustStateCheckPassedUnproven:
		how = "passed on the work arm; no base arm ran, so nothing shows this check can fail"
	case TrustStateTampered:
		how = "the check or a file it protects was changed"
	case TrustStateCouldNotRun:
		how = "the check could not run, so it says nothing about the work"
	case TrustStateRecordUntrusted:
		how = "the stored result proves nothing"
	case TrustStateNoCheck:
		how = "no check of the Mission's own was bound; project health is not completion evidence"
	case TrustStateNotDiscriminating:
		how = "the check passes without the change too (base arm passed, or the diff was empty)"
	case TrustStateNeedsPerson:
		how = "a manual review step remains, or the result was inconclusive"
	case TrustStateFailed:
		how = "rejected on the work arm"
	}
	var notes []string
	if f.Untrusted != "" {
		notes = append(notes, f.Untrusted)
	}
	if f.Detail != "" {
		notes = append(notes, f.Detail)
	}
	out := findingSubject(f) + ": " + how
	if len(notes) > 0 {
		out += " (" + strings.Join(notes, "; ") + ")"
	}
	return out
}

// overrideOrder is the precedence among problems that can override a verified
// result: integrity first, then a real failure.
var overrideOrder = []TrustState{TrustStateTampered, TrustStateRecordUntrusted, TrustStateFailed}

// laterProblem finds a tampered, untrusted or failed finding that overrides
// the verified result: the newest decisive evidence wins, integrity first.
//
// Trigger: branch audit 2026-11-13. findingOrder put verified first, so a
// check that was tampered with, or failed, AFTER a verified run still read
// verified. Rule: a problem recorded after the newest verified finding wins.
// When either side has no time on record, an integrity problem (tampered,
// record_untrusted) still wins, because nothing shows the pass came after it;
// a failure does not, since an earlier red run followed by a verified one is
// the ordinary path and must not be held against the work.
func laterProblem(findings []Finding) (TrustState, Finding, string, bool) {
	var verifiedAt time.Time
	for _, f := range findings {
		if FindingState(f) == TrustStateVerified && f.At.After(verifiedAt) {
			verifiedAt = f.At
		}
	}
	for _, want := range overrideOrder {
		var best *Finding
		note := ""
		for i := range findings {
			f := &findings[i]
			if FindingState(*f) != want {
				continue
			}
			dated := !f.At.IsZero() && !verifiedAt.IsZero()
			switch {
			case dated && f.At.After(verifiedAt):
				if best == nil || f.At.After(best.At) {
					best, note = f, "; this is newer than a verified result for the same work and overrides it"
				}
			case !dated && want != TrustStateFailed:
				if best == nil {
					best, note = f, "; a verified result is also on record, and nothing shows it came later"
				}
			}
		}
		if best != nil {
			return want, *best, note, true
		}
	}
	return "", Finding{}, "", false
}

// findingApproved reports the optional stronger mark: the verifier ended this
// attempt verified, its word for an approved check that discriminated.
func findingApproved(f Finding) bool {
	return f.Untrusted == "" && f.BaseRejected && f.Outcome == verifier.Verified
}

func armRef(ref string) string {
	if ref == "" {
		return "(commit not recorded)"
	}
	return ref
}

func checkRef(name string) string {
	if name == "" {
		return "(name not recorded)"
	}
	return name
}

// Trust decides the trust state for one Mission. Pure.
//
// Order: a declared-done Mission with nothing on trunk reads declared_done (or
// legacy) whatever else is recorded, because that mismatch is the signal; then
// the strongest finding by findingOrder; then claimed; then unknown.
func Trust(in TrustInput) TrustResult {
	if in.DeclaredDone {
		if in.PredatesTracking {
			return trustResult(TrustStateLegacy, nil,
				"marked done before this project recorded Missions in commit trailers; no evidence is expected")
		}
		return trustResult(TrustStateDeclaredDone, nil,
			"status was set to done; no commit on the default branch and no merged lane names this Mission")
	}
	for _, want := range findingOrder {
		// Among findings in the same state an approved check decides, so the
		// stronger mark is not lost behind an unapproved one.
		pick := -1
		for i := range in.Findings {
			if FindingState(in.Findings[i]) != want {
				continue
			}
			if pick < 0 {
				pick = i
			}
			if want == TrustStateVerified && findingApproved(in.Findings[i]) {
				pick = i
				break
			}
		}
		if pick >= 0 {
			if want == TrustStateVerified {
				if s, f, note, ok := laterProblem(in.Findings); ok {
					return trustResult(s, &f, findingKnownBy(s, f)+note)
				}
			}
			f := in.Findings[pick]
			return trustResult(want, &f, findingKnownBy(want, f))
		}
	}
	if in.Attempted {
		ref := in.AttemptRef
		if ref == "" {
			ref = "recorded work"
		}
		return trustResult(TrustStateClaimed, nil, ref+" names this Mission; no check evaluated it")
	}
	return trustResult(TrustStateUnknown, nil, "no run, receipt, lane or commit names this Mission")
}

// RunTrust decides the trust state for ONE run's own check results: a receipt
// row, where no Mission is in view. It is Trust with the run as the attempt,
// so a receipt row and the Mission card cannot disagree about the same
// evidence. Only the no-check wording differs, because "names this Mission"
// would be false for a run that has none. run names the run in plain words
// ("run r-1"); empty reads "this run".
//
// Trigger: the macOS Receipts list derived its own word in Swift and still
// gave verified to a passed gate with no base arm (audit, 2026-11-13).
func RunTrust(findings []Finding, run string) TrustResult {
	if run == "" {
		run = "this run"
	}
	tr := Trust(TrustInput{Findings: findings, Attempted: true, AttemptRef: run})
	if tr.State == TrustStateClaimed {
		tr.KnownBy = run + ": no check evaluated this run"
	}
	return tr
}

func trustResult(s TrustState, f *Finding, knownBy string) TrustResult {
	approved := s == TrustStateVerified && f != nil && findingApproved(*f)
	return TrustResult{State: s, Card: CardWord(s), Label: TrustLabel(s, approved), KnownBy: knownBy, Approved: approved, Finding: f}
}
