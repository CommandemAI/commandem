package teambrief

import (
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/verifier"
	"github.com/CommandemAI/commandem/internal/verifygate"
)

// GateEvidence contains recorded command observations indexed by project,
// unchanged base commit, and exact check revision.
type GateEvidence map[string]map[gateEvidenceKey]gatecontract.ResultStatus

type gateEvidenceKey struct {
	base, revision string
}

// ReadGateEvidence only reads the journal. A record never grants acceptance or
// changes a verification grade. VR6 must wire the native verifier producers.
func ReadGateEvidence(j *journal.Journal) GateEvidence {
	evidence := make(GateEvidence)
	err := verifygate.ReadCommandRecords(j, func(r verifier.Record) bool {
		status := verifygate.ObserveUnchangedBase(r)
		if status == "" || r.Check.Revision == "" {
			return true
		}
		key := gateEvidenceKey{base: r.Subject.BaseCommit, revision: r.Check.Revision}
		if evidence[r.Project] == nil {
			evidence[r.Project] = make(map[gateEvidenceKey]gatecontract.ResultStatus)
		}
		// An observed pass explains the warning even if another attempt
		// at the same base observed a rejection.
		if evidence[r.Project][key] != gatecontract.ResultPassed {
			evidence[r.Project][key] = status
		}
		return true
	})
	if err != nil {
		return nil
	}
	return evidence
}

// Apply updates the Orders gate with the exact base observation and returns
// a preview warning if that deliverable check has already passed on the base.
func (e GateEvidence) Apply(g *Gate, project, base, command string) string {
	if g.Class != "deliverable" || base == "" {
		return ""
	}
	// The launched command can differ from the trimmed display in Orders.
	revision := (verifier.Check{Command: command}).Revision()
	switch e[project][gateEvidenceKey{base, revision}] {
	case gatecontract.ResultPassed:
		return "likely not discriminating: the verifier recorded this check passing on the unchanged base"
	case gatecontract.ResultRejected:
		g.BaseFail = "seen"
	}
	return ""
}
