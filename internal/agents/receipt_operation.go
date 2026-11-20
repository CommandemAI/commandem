package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/CommandemAI/commandem/internal/runhistory"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// OperationReceiptVerdict records the integrator's two arms after the worker
// finishes. Its presence does not imply a pass or a merge.
type OperationReceiptVerdict struct {
	OperationID  string `json:"operation_id"`
	LaneID       string `json:"lane_id"`
	WorkCommit   string `json:"work_commit,omitempty"`
	BaseFailed   bool   `json:"base_failed"`
	BranchPassed bool   `json:"branch_passed"`
	Eligible     bool   `json:"eligible"`
	GateID       string `json:"gate_id,omitempty"`
	GateRevision string `json:"gate_revision,omitempty"`
}

func (v *OperationReceiptVerdict) Verified() bool {
	return v != nil && v.OperationID != "" && v.LaneID != "" && v.WorkCommit != "" &&
		v.Eligible && v.BaseFailed && v.BranchPassed
}

// AttachOperationReceiptVerdict updates the latest receipt for this exact lane
// run and branch. It uses the append/rotation lock and never duplicates usage,
// rewrites other rows, or drops newer fields it cannot decode. The result
// reports whether the identical verdict was already present.
func AttachOperationReceiptVerdict(runID, project, branch string, verdict OperationReceiptVerdict) (alreadyAttached bool, err error) {
	return updateOperationReceiptVerdict(runID, project, branch, verdict, true)
}

// PreviewOperationReceiptVerdict checks the same identity and history bounds
// without taking a write lock or modifying a receipt. It also reports
// whether the identical verdict was already present.
func PreviewOperationReceiptVerdict(runID, project, branch string, verdict OperationReceiptVerdict) (alreadyAttached bool, err error) {
	return updateOperationReceiptVerdict(runID, project, branch, verdict, false)
}

func updateOperationReceiptVerdict(runID, project, branch string, verdict OperationReceiptVerdict, apply bool) (alreadyAttached bool, err error) {
	if runID == "" || project == "" || verdict.OperationID == "" || verdict.LaneID == "" {
		return false, errors.New("missing Operation receipt identity")
	}
	path := receiptPath()
	if apply {
		if err := support.GuardTestWrite(path); err != nil {
			return false, err
		}
		release, err := store.Lock(path)
		if err != nil {
			return false, err
		}
		defer release()
	}
	payload, err := json.Marshal(verdict)
	if err != nil {
		return false, err
	}
	remaining := int64(runhistory.DefaultMaxBytes)
	for _, segment := range runhistory.ReceiptPaths(path) {
		data, err := readOperationReceiptSegment(segment, remaining)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		remaining -= int64(len(data))
		lines := bytes.SplitAfter(data, []byte("\n"))
		for i := len(lines) - 1; i >= 0; i-- {
			var receipt Receipt
			if json.Unmarshal(lines[i], &receipt) != nil || receipt.RunID != runID ||
				receipt.Project != project || receipt.Branch != branch || receipt.Kind != "op" {
				continue
			}
			if old := receipt.OperationVerdict; old != nil {
				if *old == verdict {
					return true, nil
				}
				if old.OperationID != verdict.OperationID || old.LaneID != verdict.LaneID || old.WorkCommit != verdict.WorkCommit {
					return false, errors.New("receipt already carries evidence for a different Operation lane or revision")
				}
			}
			if !apply {
				return false, nil
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(lines[i], &fields); err != nil {
				return false, err
			}
			fields["operation_verdict"] = payload
			line, err := json.Marshal(fields)
			if err != nil {
				return false, err
			}
			if bytes.HasSuffix(lines[i], []byte("\n")) {
				line = append(line, '\n')
			}
			lines[i] = line
			return false, store.WriteAtomic(segment, bytes.Join(lines, nil), 0o600)
		}
	}
	return false, fmt.Errorf("no Operation receipt for run %s in bounded history", runID)
}

func readOperationReceiptSegment(path string, remaining int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > remaining {
		return nil, errors.New("Operation receipt history exceeds the scan bound or is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, remaining+1))
	if int64(len(data)) > remaining {
		return nil, errors.New("Operation receipt history exceeds the scan bound")
	}
	return data, err
}
