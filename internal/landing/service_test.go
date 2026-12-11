package landing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLandingServiceClaimsOneAndHonorsControls(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	var ids []string
	for i := 0; i < 3; i++ {
		id, err := Submit(queue, Request{Project: "fixture", SHA: strings.Repeat("a", 40), Message: "chore: fixture"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	control := filepath.Join(root, "control.json")
	if err := UpdateControl(control, FirstAction, ids[2]); err != nil {
		t.Fatal(err)
	}
	if err := UpdateControl(control, CancelAction, ids[1]); err != nil {
		t.Fatal(err)
	}

	started := make(chan Request, 1)
	unblock := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		ran, err := RunNext(t.Context(), root, func(ctx context.Context, request Request) Outcome {
			started <- request
			select {
			case <-unblock:
			case <-ctx.Done():
			}
			return Outcome{State: "red", Exit: 17}
		})
		if err == nil && !ran {
			err = errors.New("runner did not claim a request")
		}
		done <- err
	}()
	t.Cleanup(func() {
		select {
		case <-unblock:
		default:
			close(unblock)
		}
	})

	select {
	case request := <-started:
		if request.ID != ids[2] {
			t.Fatalf("claimed %s, expected moved request %s", request.ID, ids[2])
		}
	case err := <-done:
		t.Fatalf("runner exited before claiming: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not claim a request")
	}
	active, err := ReadOutcome(root, ids[2])
	if err != nil || active.State != "gating" {
		t.Fatalf("active status = %+v: %v", active, err)
	}
	unexpected := func(context.Context, Request) Outcome {
		t.Error("runner processed an unexpected request")
		return Outcome{State: "refused", Exit: 1}
	}
	if _, err := RunNext(t.Context(), root, unexpected); !errors.Is(err, ErrRunnerBusy) {
		t.Fatalf("second runner did not refuse while busy: %v", err)
	}
	if err := UpdateControl(control, HoldAction, "app install"); err != nil {
		t.Fatal(err)
	}
	close(unblock)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	red, err := ReadOutcome(root, ids[2])
	if err != nil || red.State != "red" || red.Exit != 17 || red.OnMain {
		t.Fatalf("red result: %+v: %v", red, err)
	}
	if ran, err := RunNext(t.Context(), root, unexpected); err != nil || ran {
		t.Fatalf("hold did not stop next claim: ran=%t err=%v", ran, err)
	}
	if err := UpdateControl(control, ResumeAction, ""); err != nil {
		t.Fatal(err)
	}
	ran, err := RunNext(t.Context(), root, func(_ context.Context, request Request) Outcome {
		if request.ID != ids[0] {
			t.Errorf("resume claimed %s, want %s", request.ID, ids[0])
		}
		return Outcome{State: "conflict", Exit: 3}
	})
	if err != nil || !ran {
		t.Fatalf("resume did not reach pending request: %t %v", ran, err)
	}
	if ran, err := RunNext(t.Context(), root, unexpected); err != nil || ran {
		t.Fatalf("canceled or terminal request was rerun: %t %v", ran, err)
	}
}

func TestLandingServiceQuarantinesInvalidRequestsAndContinues(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	queue := filepath.Join(root, "queue")
	id, err := Submit(queue, Request{Project: "fixture", SHA: strings.Repeat("a", 40), Message: "chore: fixture"})
	if err != nil {
		t.Fatal(err)
	}
	badID := strings.Repeat("b", 32)
	bad := filepath.Join(queue, badID+".json")
	if err := os.WriteFile(bad, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	ran, err := RunNext(t.Context(), root, func(_ context.Context, request Request) Outcome {
		if request.ID != id {
			t.Errorf("runner selected invalid request %s", request.ID)
		}
		return Outcome{State: "red", Exit: 1}
	})
	if err != nil || !ran {
		t.Fatalf("invalid input stalled valid work: ran=%t err=%v", ran, err)
	}
	if _, err := os.Lstat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid input was not removed from the queue: %v", err)
	}
	quarantined, err := os.ReadDir(filepath.Join(root, "quarantine"))
	if err != nil || len(quarantined) != 1 {
		t.Fatalf("invalid input not preserved in quarantine: %v, %v", quarantined, err)
	}
	refused, err := ReadOutcome(root, badID)
	if err != nil || refused.State != "refused" {
		t.Fatalf("invalid input did not leave a refusal: %+v, %v", refused, err)
	}
}

func submitFixture(t *testing.T, queue string) string {
	t.Helper()
	id, err := Submit(queue, Request{Project: "fixture", SHA: strings.Repeat("a", 40), Message: "chore: fixture"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func failRun(t *testing.T) func(context.Context, Request) Outcome {
	return func(_ context.Context, request Request) Outcome {
		t.Errorf("runner selected %s", request.ID)
		return Outcome{State: "refused", Exit: 1}
	}
}

func TestQuarantineNeverOverwritesTerminalResult(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	id := submitFixture(t, queue)
	if ran, err := RunNext(t.Context(), root, func(context.Context, Request) Outcome {
		return Outcome{State: "merged", OnMain: true}
	}); err != nil || !ran {
		t.Fatalf("merge run: %t %v", ran, err)
	}
	if err := os.WriteFile(filepath.Join(queue, id+".json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if ran, err := RunNext(t.Context(), root, failRun(t)); err != nil || ran {
		t.Fatalf("garbled merged file: ran=%t err=%v", ran, err)
	}
	got, err := ReadOutcome(root, id)
	if err != nil || got.State != "merged" || !got.OnMain {
		t.Fatalf("terminal result overwritten: %+v %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(queue, id+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("garbled file stayed queued: %v", err)
	}
}

func TestUnreadableRequestIsRetriedNotRefused(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions as a non-root user")
	}
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	id := submitFixture(t, queue)
	path := filepath.Join(queue, id+".json")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if ran, err := RunNext(t.Context(), root, failRun(t)); ran {
		t.Fatalf("claimed an unreadable request: %v", err)
	}
	if _, err := ReadOutcome(root, id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("I/O error produced a result: %v", err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("valid request left the queue: %v", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if ran, err := RunNext(t.Context(), root, func(context.Context, Request) Outcome { return Outcome{State: "red", Exit: 1} }); err != nil || !ran {
		t.Fatalf("not retried after permissions returned: %t %v", ran, err)
	}
}

func TestCorruptResultDoesNotStallQueue(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	badID := submitFixture(t, queue)
	goodID := submitFixture(t, queue)
	results := filepath.Join(root, "results")
	if err := os.MkdirAll(results, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(results, badID+".json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	ran, err := RunNext(t.Context(), root, func(_ context.Context, request Request) Outcome {
		if request.ID != goodID {
			t.Errorf("selected %s", request.ID)
		}
		return Outcome{State: "red", Exit: 1}
	})
	if err != nil || !ran {
		t.Fatalf("corrupt result stalled the queue: ran=%t err=%v", ran, err)
	}
	if _, err := os.Lstat(filepath.Join(results, badID+".json.corrupt")); err != nil {
		t.Fatalf("corrupt result not preserved: %v", err)
	}
	got, err := ReadOutcome(root, badID)
	if err != nil || got.State != "refused" {
		t.Fatalf("corrupt result must fail closed as refused: %+v %v", got, err)
	}
}

func TestCorruptControlQuarantinedAndHeld(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	id := submitFixture(t, queue)
	path := filepath.Join(root, "control.json")
	if err := os.WriteFile(path, []byte("{nope"), 0600); err != nil {
		t.Fatal(err)
	}
	if ran, err := RunNext(t.Context(), root, failRun(t)); err != nil || ran {
		t.Fatalf("corrupt control: ran=%t err=%v", ran, err)
	}
	kept, err := os.ReadFile(path + ".corrupt")
	if err != nil || string(kept) != "{nope" {
		t.Fatalf("corrupt control not preserved: %q %v", kept, err)
	}
	control, err := ReadControl(path)
	if err != nil || control.Hold == "" {
		t.Fatalf("must come back held: %+v %v", control, err)
	}
	// The runner did the recovery, so the owner's first resume still refuses.
	if err := UpdateControl(path, ResumeAction, ""); !errors.Is(err, errRecovered) {
		t.Fatalf("first resume after a runner recovery must refuse: %v", err)
	}
	if err := UpdateControl(path, ResumeAction, ""); err != nil {
		t.Fatal(err)
	}
	if ran, err := RunNext(t.Context(), root, func(_ context.Context, request Request) Outcome {
		if request.ID != id {
			t.Errorf("selected %s", request.ID)
		}
		return Outcome{State: "red", Exit: 1}
	}); err != nil || !ran {
		t.Fatalf("resume after recovery: %t %v", ran, err)
	}
}

func TestResumeRecoversCorruptControlWithoutOverwritingQuarantine(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	path := filepath.Join(root, "control.json")
	if err := os.WriteFile(path+".corrupt", []byte("older"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{newer"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateControl(path, ResumeAction, ""); !errors.Is(err, errRecovered) {
		t.Fatalf("recovering resume must report the recovery, got %v", err)
	}
	if err := UpdateControl(path, ResumeAction, ""); err != nil {
		t.Fatalf("second resume: %v", err)
	}
	if old, _ := os.ReadFile(path + ".corrupt"); string(old) != "older" {
		t.Fatalf("earlier quarantine overwritten: %q", old)
	}
	matches, _ := filepath.Glob(path + ".corrupt*")
	if len(matches) != 2 {
		t.Fatalf("expected two quarantined files, got %v", matches)
	}
}

func TestQuarantineRenameKeepsEarlierQuarantine(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root := t.TempDir()
	queue := filepath.Join(root, "queue")
	submitFixture(t, queue)
	badID := strings.Repeat("b", 32)
	if err := os.MkdirAll(filepath.Join(root, "quarantine"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "quarantine", badID+".json.corrupt"), []byte("earlier"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(queue, badID+".json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RunNext(t.Context(), root, func(context.Context, Request) Outcome { return Outcome{State: "red", Exit: 1} }); err != nil {
		t.Fatal(err)
	}
	if old, _ := os.ReadFile(filepath.Join(root, "quarantine", badID+".json.corrupt")); string(old) != "earlier" {
		t.Fatalf("earlier quarantined file replaced: %q", old)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "quarantine")); len(entries) != 2 {
		t.Fatalf("quarantine entries = %d, want 2", len(entries))
	}
}
