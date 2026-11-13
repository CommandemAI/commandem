package privacyreceipt

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// The run label record: which finding kinds (email_address, ...; never a
// value) the gate labelled on text an unattended run sent. One JSON line per
// (run, new kinds), in privacy_run_labels.jsonl beside the privacy receipts,
// mode 0600, bounded to the last maxRunLabels lines.
//
// It exists because the label was held only in the memory of the process that
// ran the gate. The run receipt got it only when that same process also wrote
// the receipt, and a Debrief is always built by a later process. With the
// record on disk any process can answer "did this run send personal data".
// The privacy receipt remains the authoritative per-decision record; this is
// the pointer from a run id to it.
type runLabelLine struct {
	SchemaVersion int       `json:"schema_version"`
	RunID         string    `json:"run_id"`
	Kinds         []string  `json:"kinds"`
	Timestamp     time.Time `json:"timestamp"`
}

func runLabelPath() string { return dataPath("privacy_run_labels.jsonl") }

// kindToken reports a content-free kind name: a short lowercase identifier.
// Anything else (which could be a matched value) is never stored.
func kindToken(kind string) bool {
	if kind == "" || len(kind) > 48 {
		return false
	}
	for _, c := range kind {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

func readRunLabels(path string) (lines [][]byte, byRun map[string]map[string]bool, err error) {
	byRun = map[string]map[string]bool{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, byRun, nil
	}
	if err != nil {
		return nil, byRun, err
	}
	lines = store.SplitLines(data)
	for _, raw := range lines {
		// Read the envelope independently of v1 fields: a newer record may
		// remove or change their types. It fences even a no-op write and must
		// never be trimmed by this version's retention rule.
		var envelope struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(raw, &envelope) != nil {
			continue // preserve the existing best-effort corrupt-line reader
		}
		if envelope.SchemaVersion > 1 {
			return nil, nil, fmt.Errorf("privacy run label schema %d is newer than supported schema 1", envelope.SchemaVersion)
		}
		var l runLabelLine
		if json.Unmarshal(raw, &l) != nil || l.RunID == "" {
			continue
		}
		set := byRun[l.RunID]
		if set == nil {
			set = map[string]bool{}
			byRun[l.RunID] = set
		}
		for _, k := range l.Kinds {
			if kindToken(k) {
				set[k] = true
			}
		}
	}
	return lines, byRun, nil
}

// NoteRunLabel records that a run sent text carrying these finding kinds.
// Kinds already recorded for the run add no line. A run id or kind list that
// is empty records nothing.
func NoteRunLabel(runID string, kinds []string) error {
	if runID == "" {
		return nil
	}
	path := runLabelPath()
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	return store.WithLock(path, func() error {
		lines, byRun, err := readRunLabels(path)
		if err != nil {
			return err
		}
		var fresh []string
		seen := map[string]bool{}
		for _, k := range kinds {
			if kindToken(k) && !byRun[runID][k] && !seen[k] {
				seen[k] = true
				fresh = append(fresh, k)
			}
		}
		if len(fresh) == 0 {
			return nil
		}
		sort.Strings(fresh)
		b, err := json.Marshal(runLabelLine{SchemaVersion: 1, RunID: runID, Kinds: fresh, Timestamp: time.Now().UTC()})
		if err != nil {
			return err
		}
		if len(lines) < maxRunLabels {
			return store.AppendLine(path, b, 0o600)
		}
		// At the bound: drop the oldest lines and rewrite atomically.
		lines = append(lines[len(lines)-maxRunLabels+1:], b)
		out := make([]byte, 0, len(lines)*96)
		for _, l := range lines {
			out = append(out, l...)
			out = append(out, '\n')
		}
		return store.WriteAtomic(path, out, 0o600)
	})
}

// RunLabelKinds returns the sorted finding kinds recorded for a run, or nil.
func RunLabelKinds(runID string) []string {
	if runID == "" {
		return nil
	}
	_, byRun, err := readRunLabels(runLabelPath())
	if err != nil {
		return nil
	}
	set := byRun[runID]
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
