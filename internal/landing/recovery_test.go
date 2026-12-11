package landing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mergedRun(context.Context, Request) Outcome { return Outcome{State: "merged", OnMain: true} }

// canceledThenCorrupt cancels a queued request, then tears the ledger.
func canceledThenCorrupt(t *testing.T) (root, path, id string) {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root = t.TempDir()
	id = submitFixture(t, filepath.Join(root, "queue"))
	path = filepath.Join(root, "control.json")
	if err := UpdateControl(path, CancelAction, id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"canceled":{"`), 0600); err != nil {
		t.Fatal(err)
	}
	return
}

func executedIDs(root string) (ids []string) {
	for i := 0; i < 4; i++ {
		ran, _ := RunNext(context.Background(), root, func(_ context.Context, r Request) Outcome {
			ids = append(ids, r.ID)
			return Outcome{State: "merged"}
		})
		if !ran {
			break
		}
	}
	return
}

func assertCanceledNeverRuns(t *testing.T, root, id string) {
	t.Helper()
	for _, e := range executedIDs(root) {
		if e == id {
			t.Fatalf("canceled request %s executed", id)
		}
	}
}

// Cancel is durable outside the ledger: even with the ledger gone and two
// resumes, the canceled request never runs.
func TestCancelIsDurableOutsideLedger(t *testing.T) {
	root, path, id := canceledThenCorrupt(t)
	out, err := ReadOutcome(root, id)
	if err != nil || out.State != "refused" || out.Reason != "canceled" {
		t.Fatalf("cancel must write a terminal canceled result, got %+v err=%v", out, err)
	}
	_ = UpdateControl(path, ResumeAction, "")
	_ = UpdateControl(path, ResumeAction, "")
	assertCanceledNeverRuns(t, root, id)
}

func TestCancelDoesNotReplaceGatingOrTerminalResult(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	id := submitFixture(t, filepath.Join(root, "queue"))
	if err := writeOutcome(root, Outcome{ID: id, State: "merged", OnMain: true}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateControl(filepath.Join(root, "control.json"), CancelAction, id); err != nil {
		t.Fatal(err)
	}
	out, _ := ReadOutcome(root, id)
	if out.State != "merged" {
		t.Fatalf("cancel replaced a terminal result: %+v", out)
	}
}

// Recovery is ledger state: whoever recovers, one resume refuses and names the file.
func TestRecoveryByAnyCallerNeedsAnAcknowledgingResume(t *testing.T) {
	other := strings.Repeat("ab", 16)
	cases := map[string]func(t *testing.T, root, path string){
		"runner": func(t *testing.T, root, path string) {
			if ran, _ := RunNext(context.Background(), root, mergedRun); ran {
				t.Fatal("ran during recovery")
			}
		},
		"hold": func(t *testing.T, root, path string) {
			if err := UpdateControl(path, HoldAction, "pause"); err != nil {
				t.Fatal(err)
			}
		},
		"cancel-other":  func(t *testing.T, root, path string) { _ = UpdateControl(path, CancelAction, other) },
		"reorder-other": func(t *testing.T, root, path string) { _ = UpdateControl(path, FirstAction, other) },
		"quarantine-only": func(t *testing.T, root, path string) {
			if err := os.Rename(path, path+".corrupt"); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, recover := range cases {
		t.Run(name, func(t *testing.T) {
			root, path, id := canceledThenCorrupt(t)
			// Model a lost cancellation: drop the durable result too, so only
			// the ledger state can stop the request.
			_ = os.Remove(filepath.Join(root, "results", id+".json"))
			recover(t, root, path)
			err := UpdateControl(path, ResumeAction, "")
			if err == nil || !strings.Contains(err.Error(), "control.json.corrupt") {
				t.Fatalf("first resume after %s recovery must refuse and name the file, got %v", name, err)
			}
			if ran, _ := RunNext(context.Background(), root, mergedRun); ran {
				t.Fatal("ran after the refused resume")
			}
			if err := UpdateControl(path, ResumeAction, ""); err != nil {
				t.Fatalf("second resume is the acknowledgment: %v", err)
			}
		})
	}
}

func TestHoldKeepsRecoveryNotice(t *testing.T) {
	_, path, _ := canceledThenCorrupt(t)
	c, err := ApplyControl(path, HoldAction, "pause")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Recovered, "control.json.corrupt") || c.Hold != "pause" {
		t.Fatalf("hold must keep the recovery notice: %+v", c)
	}
}

func TestListRequestsSkipsNewerSchema(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	queue := filepath.Join(t.TempDir(), "queue")
	good := submitFixture(t, queue)
	newer := submitFixture(t, queue)
	p := filepath.Join(queue, newer+".json")
	data, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(data), `"schema":1`, `"schema":2`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	reqs, skipped, err := ListRequests(queue)
	if err != nil || len(reqs) != 1 || reqs[0].ID != good || len(skipped) != 1 || skipped[0] != newer {
		t.Fatalf("reqs=%v skipped=%v err=%v", reqs, skipped, err)
	}
}

func TestQuarantineOnlyHoldReportsListError(t *testing.T) {
	// A directory whose name holds glob metacharacters made Glob fail and the
	// error read as "no quarantine", opening the queue.
	dir := filepath.Join(t.TempDir(), "[")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "control.json")
	if err := os.WriteFile(path+".corrupt", []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := ReadControl(path)
	if err != nil || c.Hold == "" {
		t.Fatalf("quarantine-only under a bracketed dir must read as held: %+v err=%v", c, err)
	}
	// And an unreadable directory is an error, not "unheld".
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if os.Geteuid() != 0 {
		if _, err := ReadControl(path); err == nil {
			t.Fatal("unreadable directory must fail closed")
		}
	}
}
