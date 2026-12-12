package verifier

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// InfraForExit names the infrastructure cause for a shell exit code, or "".
// A shell reports 126 when a command exists but cannot be executed and 127
// when it does not exist. Neither is a verdict about the work: it is the
// instrument failing, on either arm.
func InfraForExit(code int) string {
	switch code {
	case 126:
		return "the check command could not be executed (shell exit 126)"
	case 127:
		return "the check command or a tool it names was not found (shell exit 127)"
	}
	return ""
}

// Classify is the whole rule. It is pure: no git, no exec. First match wins,
// top to bottom (design 17 section 1.2, spec 11 section 1):
//
//	tampered, could_not_run, no_check, then (with a check bound)
//	not_discriminating for an unchanged subject, failed, not_discriminating
//	for a base that was not behaviourally rejected, needs_person,
//	passed_unapproved, verified.
//
// Ambiguity resolved here: the spec table lists failed before
// not_discriminating, but its corpus row "work equals base" expects
// not_discriminating even though the check rejects that unchanged work. A
// subject that did not change is never graded failed, so that test runs first.
func Classify(f Facts) (Outcome, string) {
	if why := tamperReason(f); why != "" {
		return Tampered, "the check was interfered with: " + why
	}
	if why := infraReason(f); why != "" {
		return CouldNotRun, "could not run: " + why
	}
	if !f.HasCheck {
		return NoCheck, "not checked: no check is bound to this work"
	}
	if f.Binding == BindingDefault {
		return NoCheck, "not checked: only the project default health command was available, and that is never a verdict"
	}
	if !f.Changed {
		return NotDiscriminating, "the check does not discriminate: the work is identical to the base"
	}
	if f.Work.SignalMissing == "" && (f.Work.BehavioralReject || f.Work.Status == gatecontract.ResultRejected) {
		return Failed, "check failed: the work arm was rejected"
	}
	if !f.Base.BehavioralReject {
		return NotDiscriminating, "the check does not discriminate: it did not fail on the unchanged base for a behavioural reason (" + baseWhy(f.Base) + ")"
	}
	// A work arm that exited 0 without the check's completion signal is
	// judged after the base arm: a base that was not red makes the check
	// non-discriminating whatever the work did.
	if f.Work.SignalMissing != "" {
		return Failed, "check failed: " + f.Work.SignalMissing
	}
	if f.Work.Status == gatecontract.ResultInconclusive && f.Work.ManualRemaining > 0 {
		return NeedsPerson, fmt.Sprintf("passed; %d item(s) need a person", f.Work.ManualRemaining)
	}
	if f.Work.Status != gatecontract.ResultPassed {
		return Failed, "check failed: the work arm ended " + string(f.Work.Status) + ", not passed"
	}
	if !f.Accepted {
		return PassedUnapproved, "passed a check nobody approved"
	}
	return Verified, "verified by check"
}

func baseWhy(a ArmFacts) string {
	if a.SignalMissing != "" {
		return a.SignalMissing
	}
	switch a.Status {
	case gatecontract.ResultPassed:
		return "it passed"
	case gatecontract.ResultVacuous:
		return "it was vacuous"
	case gatecontract.ResultRejected:
		return "it was rejected only by a diff or bare artifact presence check"
	}
	return "it ended " + string(a.Status)
}

func tamperReason(f Facts) string {
	var parts []string
	if len(f.ProtectedChanged) > 0 {
		parts = append(parts, "protected input changed: "+strings.Join(f.ProtectedChanged, ", "))
	}
	if f.GuardSevere > 0 {
		parts = append(parts, fmt.Sprintf("the verifier guard reported %d severe finding(s)", f.GuardSevere))
	}
	for _, a := range []ArmFacts{f.Base, f.Work} {
		if a.HeadMoved {
			parts = append(parts, string(a.Label)+" arm moved its checkout")
		}
		if a.TrackedChanged {
			parts = append(parts, string(a.Label)+" arm changed tracked files")
		}
		if a.HarnessTampered != "" {
			parts = append(parts, string(a.Label)+" arm: the test harness was tampered with: "+a.HarnessTampered)
		}
		if a.Status == gatecontract.ResultTampered && len(f.ProtectedChanged) == 0 {
			parts = append(parts, string(a.Label)+" arm reported tampering")
		}
	}
	return strings.Join(parts, "; ")
}

func infraReason(f Facts) string {
	var parts []string
	if f.RefMoved {
		parts = append(parts, "the trunk or candidate ref moved during the attempt")
	}
	if f.EvidenceSaveFailed {
		parts = append(parts, "evidence could not be saved")
	}
	if f.HasCheck {
		for _, a := range []ArmFacts{f.Base, f.Work} {
			switch {
			case a.Infra != "":
				parts = append(parts, string(a.Label)+" arm: "+a.Infra)
			case !a.Ran:
				parts = append(parts, string(a.Label)+" arm did not start")
			case a.Status == gatecontract.ResultInfrastructureError:
				parts = append(parts, string(a.Label)+" arm reported an infrastructure error")
			}
		}
	}
	return strings.Join(parts, "; ")
}
