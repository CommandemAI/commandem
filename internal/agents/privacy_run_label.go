package agents

import (
	"sort"
	"sync"
)

// An unattended run has no chat to show a label in. When the gate admits a
// request of such a run with a personal-data label, the finding kinds
// (email_address, ...; never a value) are noted here under the run id, and
// AppendReceipt copies them onto the run's receipt as personal_data_sent. The
// Debrief then shows one quiet line. The privacy receipt remains the
// authoritative record; this is the pointer from the run to it.
//
// In memory, in the process that both runs the gate and writes the receipt
// (the runner). Bounded: at most maxRunLabelRuns runs are remembered.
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
}

// privacyRunLabelKinds returns the sorted kinds noted for a run, or nil. It
// does not forget them: a run can write more than one receipt.
func privacyRunLabelKinds(runID string) []string {
	runLabels.mu.Lock()
	defer runLabels.mu.Unlock()
	set := runLabels.kinds[runID]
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

func resetPrivacyRunLabels() {
	runLabels.mu.Lock()
	defer runLabels.mu.Unlock()
	runLabels.kinds = map[string]map[string]bool{}
	runLabels.order = nil
}
