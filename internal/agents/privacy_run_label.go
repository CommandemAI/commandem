package agents

import (
	"sort"
	"sync"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
)

// An unattended run has no chat to show a label in. When the gate admits a
// request of such a run with a personal-data label, the finding kinds
// (email_address, ...; never a value) are noted under the run id, and
// AppendReceipt copies them onto the run's receipt as personal_data_sent. The
// Debrief then shows one quiet line. The privacy receipt remains the
// authoritative record; this is the pointer from the run to it.
//
// The note is written twice: to an in-memory registry (bounded to
// maxRunLabelRuns runs) and to the durable run label record
// (privacyreceipt.NoteRunLabel). Memory alone held it only while the process
// that ran the gate was alive, so a receipt written by another process (a run
// finished by a second runner) and every Debrief, which is always a later
// process, could miss it. The record is deliberately not a field on the run
// record: that struct lives in files reserved to another lane.
const maxRunLabelRuns = 512

var runLabels = struct {
	mu    sync.Mutex
	kinds map[string]map[string]bool
	order []string
}{kinds: map[string]map[string]bool{}}

// notePrivacyRunLabel records that this run sent text carrying these kinds.
func notePrivacyRunLabel(runID string, kinds []string) {
	if runID == "" || len(kinds) == 0 {
		return
	}
	runLabels.mu.Lock()
	defer runLabels.mu.Unlock()
	set := runLabels.kinds[runID]
	if set == nil {
		for len(runLabels.order) >= maxRunLabelRuns {
			delete(runLabels.kinds, runLabels.order[0])
			runLabels.order = runLabels.order[1:]
		}
		set = map[string]bool{}
		runLabels.kinds[runID] = set
		runLabels.order = append(runLabels.order, runID)
	}
	for _, k := range kinds {
		set[k] = true
	}
	// Best effort, like the receipt append its callers already discard: a
	// label that cannot be written must not fail the run it describes.
	if err := privacyreceipt.NoteRunLabel(runID, kinds); err != nil {
		log.Warnf("privacy: run %s label could not be recorded: %v", runID, err)
	}
}

// privacyRunLabelKinds returns the sorted kinds noted for a run, from the
// durable record and this process's memory, or nil. It does not forget them:
// a run can write more than one receipt.
func privacyRunLabelKinds(runID string) []string {
	if runID == "" {
		return nil
	}
	set := map[string]bool{}
	for _, k := range privacyreceipt.RunLabelKinds(runID) {
		set[k] = true
	}
	runLabels.mu.Lock()
	for k := range runLabels.kinds[runID] {
		set[k] = true
	}
	runLabels.mu.Unlock()
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// PrivacyRunLabel returns the finding kinds recorded for a run (kinds only,
// never a value), or nil. It reads the durable record, so it answers for a
// run noted by another process.
func PrivacyRunLabel(runID string) []string { return privacyRunLabelKinds(runID) }

func resetPrivacyRunLabels() {
	runLabels.mu.Lock()
	defer runLabels.mu.Unlock()
	runLabels.kinds = map[string]map[string]bool{}
	runLabels.order = nil
}
