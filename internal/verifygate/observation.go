package verifygate

import (
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/verifier"
)

// ObserveUnchangedBase returns a pass or behavioral rejection actually seen
// on a clean, unmodified base. A work result cannot supply a base observation.
func ObserveUnchangedBase(record verifier.Record) gatecontract.ResultStatus {
	switch record.Outcome {
	case verifier.Failed, verifier.NotDiscriminating, verifier.NeedsPerson, verifier.PassedUnapproved, verifier.Verified:
	default:
		return ""
	}
	for _, arm := range record.Arms {
		if arm.Label != string(verifier.ArmBase) {
			continue
		}
		if !arm.Ran || arm.Infra != "" || len(arm.Overlaid) != 0 || arm.Commit == "" || arm.Commit != record.Subject.BaseCommit {
			return ""
		}
		status := gatecontract.ResultStatus(arm.Observed)
		if status == gatecontract.ResultPassed || (status == gatecontract.ResultRejected && arm.BehavioralReject) {
			return status
		}
		return ""
	}
	return ""
}
