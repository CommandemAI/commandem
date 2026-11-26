package reviewreceipt

import (
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/verifygate"
)

// FindVerifierRecord searches the native verifier journal for the exact
// landing subject and check. A pass on the unchanged base takes precedence
// over a rejection or an attempt without a usable base observation.
func FindVerifierRecord(j *journal.Journal, subject LandingSubject, report *readyreport.Report) (*verifier.Record, error) {
	if !matchesReady(subject, report) || report.TestCommand == "" {
		return nil, nil
	}
	revision := (verifier.Check{Command: report.TestCommand}).Revision()
	var record *verifier.Record
	err := verifygate.ReadCommandRecords(j, func(r verifier.Record) bool {
		if !matchesVerifier(subject, revision, &r) {
			return true
		}
		status := verifygate.ObserveUnchangedBase(r)
		if record == nil || status != "" {
			record = &r
		}
		return status != gatecontract.ResultPassed
	})
	if err != nil {
		return nil, err
	}
	return record, nil
}
