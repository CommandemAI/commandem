package verifygate

import (
	"encoding/json"
	"strings"

	"github.com/CommandemAI/commandem/internal/journal"
	"github.com/CommandemAI/commandem/internal/verifier"
)

// ReadCommandRecords visits native verifier records from the local journal.
// A generic recorded outcome or an agent-attributed event supplies no
// independent observation.
func ReadCommandRecords(j *journal.Journal, visit func(verifier.Record) bool) error {
	_, _, err := j.Scan(journal.Cursor{}, func(_ journal.Ref, e journal.Event) bool {
		if e.V != journal.Version || e.Type != journal.CheckRunCompleted || e.Actor.Kind != "commandem" {
			return true
		}
		var r verifier.Record
		if json.Unmarshal(e.Payload, &r) != nil || r.Schema != 1 || r.Check.Kind != "command" ||
			r.Project == "" || e.Subject.Project != r.Project || r.ID == "" || e.Subject.Verification != r.ID {
			return true
		}
		if revision := e.Subject.Check; revision != "" && revision != r.Check.Revision && !strings.HasSuffix(revision, "@"+r.Check.Revision) {
			return true
		}
		return visit(r)
	})
	return err
}
