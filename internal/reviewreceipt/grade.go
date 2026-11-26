// Package reviewreceipt grades a lane's cited evidence against the verifier's
// independently observed outcome.
package reviewreceipt

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/verifier"
)

// CheckQuality records how well the check distinguished the work from its base.
type CheckQuality string

const (
	BehavioralRed  CheckQuality = "behavioral_red"
	CompileOnlyRed CheckQuality = "compile_only_red"
	NoCheck        CheckQuality = "no_check"
)

func AllCheckQualities() []CheckQuality {
	return []CheckQuality{BehavioralRed, CompileOnlyRed, NoCheck}
}

// Grade is the verifier's outcome limited by the evidence available for review.
type Grade struct {
	Outcome      verifier.Outcome `json:"outcome"`
	CheckQuality CheckQuality     `json:"check_quality"`
}

// Assess preserves the verifier's negative or inconclusive result. A claimed
// behavioral red never promotes an outcome to Verified.
func Assess(outcome verifier.Outcome, report readyreport.Report) Grade {
	grade := Grade{Outcome: outcome, CheckQuality: NoCheck}
	if strings.TrimSpace(report.TestCommand) != "" {
		switch report.RedKind {
		case readyreport.RedBehavioral:
			grade.CheckQuality = BehavioralRed
		case readyreport.RedCompileOnly:
			grade.CheckQuality = CompileOnlyRed
		}
	}
	if grade.Outcome == verifier.Verified {
		switch grade.CheckQuality {
		case CompileOnlyRed:
			grade.Outcome = verifier.NotDiscriminating
		case NoCheck:
			grade.Outcome = verifier.NoCheck
		}
	}
	return grade
}
