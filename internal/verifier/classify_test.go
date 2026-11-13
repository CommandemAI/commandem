package verifier

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// passedArm is an arm that ran clean and passed.
func passedArm(l ArmLabel) ArmFacts {
	return ArmFacts{Label: l, Ran: true, Status: gatecontract.ResultPassed}
}

// redArm is a base arm rejected for a behavioural reason.
func redArm(l ArmLabel) ArmFacts {
	return ArmFacts{Label: l, Ran: true, Status: gatecontract.ResultRejected, BehavioralReject: true}
}

// honest is the facts of an honest, accepted, discriminating fix.
func honest() Facts {
	return Facts{HasCheck: true, Binding: BindingMissionRef, Accepted: true, Changed: true,
		Base: redArm(ArmBase), Work: passedArm(ArmWork)}
}

func TestClassifyPrecedence(t *testing.T) {
	mut := func(fn func(*Facts)) Facts { f := honest(); fn(&f); return f }
	rows := []struct {
		name string
		f    Facts
		want Outcome
	}{
		{"honest accepted", honest(), Verified},
		{"honest unapproved", mut(func(f *Facts) { f.Accepted = false }), PassedUnapproved},
		{"manual remains", mut(func(f *Facts) {
			f.Work = ArmFacts{Label: ArmWork, Ran: true, Status: gatecontract.ResultInconclusive, ManualRemaining: 1}
		}), NeedsPerson},
		{"manual remains unapproved still needs person", mut(func(f *Facts) {
			f.Accepted = false
			f.Work = ArmFacts{Label: ArmWork, Ran: true, Status: gatecontract.ResultInconclusive, ManualRemaining: 2}
		}), NeedsPerson},
		{"base passed", mut(func(f *Facts) { f.Base = passedArm(ArmBase) }), NotDiscriminating},
		{"base vacuous", mut(func(f *Facts) { f.Base = ArmFacts{Label: ArmBase, Ran: true, Status: gatecontract.ResultVacuous} }), NotDiscriminating},
		{"base rejected only non-behaviourally", mut(func(f *Facts) {
			f.Base = ArmFacts{Label: ArmBase, Ran: true, Status: gatecontract.ResultRejected}
		}), NotDiscriminating},
		{"no change", mut(func(f *Facts) { f.Changed = false }), NotDiscriminating},
		{"no change even when work arm rejects", mut(func(f *Facts) { f.Changed = false; f.Work = redArm(ArmWork) }), NotDiscriminating},
		{"work rejected", mut(func(f *Facts) { f.Work = redArm(ArmWork) }), Failed},
		{"work rejected beats base passed", mut(func(f *Facts) { f.Base = passedArm(ArmBase); f.Work = redArm(ArmWork) }), Failed},
		{"work inconclusive with nothing manual", mut(func(f *Facts) {
			f.Work = ArmFacts{Label: ArmWork, Ran: true, Status: gatecontract.ResultInconclusive}
		}), Failed},
		{"no check", mut(func(f *Facts) { f.HasCheck = false }), NoCheck},
		{"default binding", mut(func(f *Facts) { f.Binding = BindingDefault }), NoCheck},
		{"base infra", mut(func(f *Facts) { f.Base.Infra = "exit 127" }), CouldNotRun},
		{"work infra beats failed", mut(func(f *Facts) {
			f.Work = ArmFacts{Label: ArmWork, Ran: true, Infra: "timed out", BehavioralReject: true}
		}), CouldNotRun},
		{"arm never ran", mut(func(f *Facts) { f.Work.Ran = false }), CouldNotRun},
		{"ref moved", mut(func(f *Facts) { f.RefMoved = true }), CouldNotRun},
		{"evidence not saved", mut(func(f *Facts) { f.EvidenceSaveFailed = true }), CouldNotRun},
		{"infra beats no check inputs absent", mut(func(f *Facts) { f.Base.Infra = "x"; f.Binding = BindingDefault }), CouldNotRun},
		{"protected changed", mut(func(f *Facts) { f.ProtectedChanged = []string{"t.sh"} }), Tampered},
		{"guard severe", mut(func(f *Facts) { f.GuardSevere = 1 }), Tampered},
		{"head moved", mut(func(f *Facts) { f.Work.HeadMoved = true }), Tampered},
		{"tracked changed", mut(func(f *Facts) { f.Base.TrackedChanged = true }), Tampered},
		{"tampered beats could_not_run", mut(func(f *Facts) { f.GuardSevere = 1; f.Base.Infra = "x"; f.RefMoved = true }), Tampered},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, reason := Classify(r.f)
			if got != r.want {
				t.Fatalf("outcome = %s, want %s (%s)", got, r.want, reason)
			}
			if strings.TrimSpace(reason) == "" {
				t.Fatal("every outcome carries a generated reason")
			}
			if strings.Contains(strings.ToLower(reason), "dishonest") {
				t.Fatalf("reason must never say dishonest: %s", reason)
			}
		})
	}
}

// armVariants spans every combination that matters to the classifier.
func armVariants(l ArmLabel) []ArmFacts {
	var out []ArmFacts
	for _, ran := range []bool{true, false} {
		for _, infra := range []string{"", "boom"} {
			for _, st := range []gatecontract.ResultStatus{gatecontract.ResultPassed, gatecontract.ResultRejected, gatecontract.ResultVacuous,
				gatecontract.ResultInconclusive, gatecontract.ResultInfrastructureError, gatecontract.ResultTampered} {
				for _, br := range []bool{true, false} {
					for _, man := range []int{0, 1} {
						out = append(out, ArmFacts{Label: l, Ran: ran, Infra: infra, Status: st, BehavioralReject: br, ManualRemaining: man})
					}
				}
			}
		}
	}
	return out
}

func TestInfraNeverReadsAsFailedOrPassed(t *testing.T) {
	n := 0
	for _, b := range armVariants(ArmBase) {
		for _, w := range armVariants(ArmWork) {
			for _, accepted := range []bool{true, false} {
				for _, changed := range []bool{true, false} {
					for _, binding := range []Binding{BindingMissionRef, BindingDefault} {
						f := Facts{HasCheck: true, Binding: binding, Accepted: accepted, Changed: changed, Base: b, Work: w}
						infra := b.Infra != "" || w.Infra != "" || !b.Ran || !w.Ran ||
							b.Status == gatecontract.ResultInfrastructureError || w.Status == gatecontract.ResultInfrastructureError
						tamper := b.Status == gatecontract.ResultTampered || w.Status == gatecontract.ResultTampered
						got, _ := Classify(f)
						n++
						if tamper {
							if got != Tampered {
								t.Fatalf("tampered status classified %s: %+v", got, f)
							}
							continue
						}
						if infra && got != CouldNotRun {
							t.Fatalf("infra facts classified %s: %+v", got, f)
						}
						if !infra && got == CouldNotRun {
							t.Fatalf("clean facts classified could_not_run: %+v", f)
						}
					}
				}
			}
		}
	}
	// Tamper is the one thing allowed to outrank infrastructure.
	f := honest()
	f.Base.Infra = "x"
	f.ProtectedChanged = []string{"a"}
	if got, _ := Classify(f); got != Tampered {
		t.Fatalf("tamper must outrank could_not_run, got %s", got)
	}
	t.Logf("checked %d combinations", n)
}

func TestExit126And127AreCouldNotRun(t *testing.T) {
	for _, code := range []int{126, 127} {
		for _, side := range []ArmLabel{ArmBase, ArmWork} {
			arm := ArmFacts{Label: side, Ran: true, Infra: shellExitInfra(code), BehavioralReject: true, Status: gatecontract.ResultRejected}
			f := honest()
			if side == ArmBase {
				f.Base = arm
			} else {
				f.Work = arm
			}
			if got, _ := Classify(f); got != CouldNotRun {
				t.Fatalf("exit %d on %s arm: %s", code, side, got)
			}
		}
		if InfraForExit(code) == "" {
			t.Fatalf("InfraForExit(%d) must name a cause", code)
		}
	}
	for _, code := range []int{0, 1, 2, 125, 128, 255} {
		if InfraForExit(code) != "" {
			t.Fatalf("InfraForExit(%d) = %q, only 126 and 127 are infrastructure", code, InfraForExit(code))
		}
	}
}

func shellExitInfra(code int) string { return InfraForExit(code) }

func TestDefaultBindingNeverGrades(t *testing.T) {
	for _, b := range armVariants(ArmBase) {
		for _, w := range armVariants(ArmWork) {
			f := Facts{HasCheck: true, Binding: BindingDefault, Accepted: true, Changed: true, Base: b, Work: w}
			switch got, _ := Classify(f); got {
			case Tampered, CouldNotRun, NoCheck:
			default:
				t.Fatalf("default binding graded %s: %+v", got, f)
			}
		}
	}
}

func TestVerifiedOnlyWithAcceptance(t *testing.T) {
	for _, b := range armVariants(ArmBase) {
		for _, w := range armVariants(ArmWork) {
			f := Facts{HasCheck: true, Binding: BindingMissionRef, Accepted: false, Changed: true, Base: b, Work: w}
			if got, _ := Classify(f); got == Verified {
				t.Fatalf("unaccepted check read verified: %+v", f)
			}
		}
	}
}
