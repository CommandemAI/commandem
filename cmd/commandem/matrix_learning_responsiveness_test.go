package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// The fixture first records its healthy anchors using the explicitly generous
// contract-test budget. Only the measured actual command uses production's
// 20ms budget. No provider or socket is involved.
func matrixLearningResponsiveCommand(t *testing.T, stage string) []string {
	t.Helper()
	p := matrixLearningFixture(t, true)
	switch stage {
	case "prepared":
		return []string{"transition", "preview", "--json", "--from-project", "P",
			"--from-provider", "codex", "--from-session", "s1", "--from-node", p.Plan.Source.Session.MatrixNodeID,
			"--to-project", "P", "--to-provider", "claude", "--reason", "agent_change", "--intent", "continue", "--policy", "matrix_bridge"}
	case "reviewed":
		return []string{"transition", "review", "--json", "--preview-file", matrixLearningWriteJSON(t, "responsive-preview.json", p),
			"--select", p.Preview.Items[1].CandidateID}
	case "delivered":
		r := matrixLearningReviewFixture(t, p)
		return []string{"transition", "deliver", "--json", "--delivery-file",
			matrixLearningWriteJSON(t, "responsive-delivery.json", matrixLearningDeliveryFixture(t, r))}
	default:
		t.Fatalf("unknown synthetic capture stage %q", stage)
		return nil
	}
}

func matrixLearningAssertResponsiveOutput(t *testing.T, stage string, code int, output string) {
	t.Helper()
	if code != 0 {
		t.Fatalf("recorder changed valid %s command exit: code=%d output=%s", stage, code, output)
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("%s result is not valid JSON: %v output=%s", stage, err, output)
	}
	key := map[string]string{"prepared": "preview", "reviewed": "reviewed", "delivered": "manifest_id"}[stage]
	if raw := result[key]; len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
		t.Fatalf("%s command lost its normal result field %s: %s", stage, key, output)
	}
	if stage == "reviewed" {
		var reviewed struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(result[key], &reviewed); err != nil || reviewed.Status != "ready" {
			t.Fatalf("recorder changed ready review: %v %s", err, output)
		}
	}
}

func matrixLearningResponsiveRecordCount(t *testing.T) int {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(matrixLearningStore().Root, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return len(paths)
}

func TestMatrixLearningActualCommandsReturnBeforeBlockedRecorder(t *testing.T) {
	for _, stage := range []string{"prepared", "reviewed", "delivered"} {
		t.Run(stage, func(t *testing.T) {
			args := matrixLearningResponsiveCommand(t, stage)
			matrixLearningDrainForTest(t)
			before := matrixLearningResponsiveRecordCount(t)
			oldBudget, oldRun := matrixLearningWaitBudget, matrixLearningRunRecord
			matrixLearningWaitBudget = matrixLearningDeliveryBudget
			if matrixLearningWaitBudget != 20*time.Millisecond {
				t.Fatal("latency control must use the production 20ms budget")
			}
			release := make(chan struct{})
			started, finished := make(chan struct{}, 2), make(chan struct{}, 2)
			var workers atomic.Int32
			matrixLearningRunRecord = func(ctx context.Context, record func(context.Context)) {
				workers.Add(1)
				started <- struct{}{}
				defer func() { finished <- struct{}{} }()
				<-release // deliberately noncooperative, like a stalled regular-file syscall
				record(ctx)
			}
			released := false
			t.Cleanup(func() {
				defer func() { matrixLearningWaitBudget, matrixLearningRunRecord = oldBudget, oldRun }()
				if !released {
					close(release)
				}
				matrixLearningDrainForTest(t)
			})
			start := time.Now()
			code, output := execVerb(t, args...)
			elapsed := time.Since(start)
			matrixLearningAssertResponsiveOutput(t, stage, code, output)
			if elapsed > time.Second {
				t.Errorf("%s caller did not return while recorder remained blocked: %s", stage, elapsed)
			}
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("actual command never admitted the blocked recorder")
			}
			select {
			case <-finished:
				t.Fatal("fake recorder was not held through command output and exit")
			default:
			}
			// A second real invocation must still return its valid result, but
			// cannot start another recorder while this one occupies the slot.
			code, output = execVerb(t, args...)
			matrixLearningAssertResponsiveOutput(t, stage, code, output)
			if workers.Load() != 1 {
				t.Errorf("second actual command spawned another blocked recorder: %d", workers.Load())
			}
			if got := matrixLearningResponsiveRecordCount(t); got != before {
				t.Errorf("blocked recorder wrote before release: got=%d before=%d", got, before)
			}
			close(release)
			released = true
			select {
			case <-finished:
			case <-time.After(5 * time.Second):
				t.Fatal("owned blocked recorder did not join after release")
			}
			matrixLearningDrainForTest(t)
			if got := matrixLearningResponsiveRecordCount(t); got != before {
				t.Errorf("canceled recorder continued writing after release: got=%d before=%d", got, before)
			}
		})
	}
}

func TestMatrixLearningActualCommandsRefuseHeldStoreWithoutContinuation(t *testing.T) {
	for _, stage := range []string{"prepared", "reviewed", "delivered"} {
		t.Run(stage, func(t *testing.T) {
			args := matrixLearningResponsiveCommand(t, stage)
			matrixLearningDrainForTest(t)
			oldBudget := matrixLearningWaitBudget
			matrixLearningWaitBudget = matrixLearningDeliveryBudget
			t.Cleanup(func() {
				defer func() { matrixLearningWaitBudget = oldBudget }()
				matrixLearningDrainForTest(t)
			})
			before := matrixLearningResponsiveRecordCount(t)
			lock, err := os.OpenFile(filepath.Join(matrixLearningStore().Root, ".lock"), os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			locked, err := filelock.TryLock(lock)
			if err != nil || !locked {
				t.Fatalf("held flat-store lock control was not delivered: locked=%v err=%v", locked, err)
			}
			defer filelock.Unlock(lock)
			start := time.Now()
			code, output := execVerb(t, args...)
			elapsed := time.Since(start)
			matrixLearningAssertResponsiveOutput(t, stage, code, output)
			if elapsed > time.Second {
				t.Errorf("held flat-store lock delayed %s command: %s", stage, elapsed)
			}
			// Join while the lock remains held. A recorder that waits for the
			// lock instead of refusing cannot pass this control.
			matrixLearningDrainForTest(t)
			if got := matrixLearningResponsiveRecordCount(t); got != before {
				t.Errorf("held store accepted a new observation: got=%d before=%d", got, before)
			}
			if err := filelock.Unlock(lock); err != nil {
				t.Fatal(err)
			}
			matrixLearningDrainForTest(t)
			if got := matrixLearningResponsiveRecordCount(t); got != before {
				t.Errorf("recorder continued after later unlock: got=%d before=%d", got, before)
			}
		})
	}
}
