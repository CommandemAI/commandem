package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/donereceipt"
	"github.com/CommandemAI/commandem/internal/rules"
)

// doneReceiptRepo makes a repo whose branch "feat" changed internal/foo, and
// points HOME, the support dir and the cwd at private places.
func doneReceiptRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@users.noreply.github.com", "-c", "commit.gpgsign=false"}, args...)...)
		c.Dir = root
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "README"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("switch", "-q", "-c", "feat")
	if err := os.MkdirAll(filepath.Join(root, "internal/foo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal/foo/foo.go"), []byte("package foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-q", "-m", "feat")
	t.Chdir(root)
	registerForTest(t, "repoA", t.TempDir())
	return root
}

func readyNote(t *testing.T) string {
	t.Helper()
	code, out := execVerb(t, "announce", "repoA", "READY abc on feat: done", "--kind", "ready", "--json")
	if code != 0 {
		t.Fatalf("announce exit %d\n%s", code, out)
	}
	recs, err := announce.List()
	if err != nil || len(recs) == 0 {
		t.Fatalf("no staged record: %v", err)
	}
	return recs[len(recs)-1].Message
}

func gaps(t *testing.T) []rules.AdmiralEscalation {
	t.Helper()
	var rows []rules.AdmDoneGap
	for _, r := range donereceipt.OpenGaps(time.Now()) {
		rows = append(rows, rules.AdmDoneGap{Project: r.Project, Branch: r.Branch, Head: r.Head, Worktree: r.Worktree, Missing: r.Missing, At: r.At})
	}
	return rules.DoneReceiptTriggers(rows)
}

func slotReceipt(t *testing.T, cwd, cmd string, exit int) {
	t.Helper()
	if err := buildslot.AppendRecord(buildslot.Record{Label: "t", CWD: cwd, Command: cmd, ExitCode: exit, FinishedAt: time.Now().Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
}

func TestReadyWithoutReceiptDisclosesAndRaisesOneItem(t *testing.T) {
	doneReceiptRepo(t)
	msg := readyNote(t)
	if !strings.Contains(msg, "No passing slot-run test receipt covers: internal/foo") {
		t.Fatalf("note missing from handoff: %q", msg)
	}
	// A second READY for the same head stays one item.
	readyNote(t)
	if g := gaps(t); len(g) != 1 || g[0].Trigger != rules.TriggerDoneWithoutReceipt {
		t.Fatalf("want one attention item, got %+v", g)
	}
	st := admiral.Gather(admiral.Sources{DoneGaps: func() ([]rules.AdmDoneGap, error) {
		var rows []rules.AdmDoneGap
		for _, r := range donereceipt.OpenGaps(time.Now()) {
			rows = append(rows, rules.AdmDoneGap{Project: r.Project, Branch: r.Branch, Head: r.Head, Worktree: r.Worktree, Missing: r.Missing, At: r.At})
		}
		return rows, nil
	}})
	found := 0
	for _, e := range st.Escalations {
		if e.Trigger == rules.TriggerDoneWithoutReceipt {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("Lookout shows %d done_without_test_receipt items, want 1", found)
	}
}

func TestReadyWithPassingReceiptIsQuiet(t *testing.T) {
	root := doneReceiptRepo(t)
	slotReceipt(t, root, "go test ./internal/foo", 0)
	if msg := readyNote(t); strings.Contains(msg, "receipt check") {
		t.Fatalf("unexpected note: %q", msg)
	}
	if g := gaps(t); len(g) != 0 {
		t.Fatalf("unexpected attention item: %+v", g)
	}
}

func TestReadyIgnoresFailingAndForeignReceipts(t *testing.T) {
	root := doneReceiptRepo(t)
	slotReceipt(t, root, "go test ./internal/foo", 1)
	slotReceipt(t, t.TempDir(), "go test ./...", 0)
	if msg := readyNote(t); !strings.Contains(msg, "internal/foo") {
		t.Fatalf("failing or foreign receipt counted: %q", msg)
	}
}

func TestLaterCleanHandoffClearsEarlierGap(t *testing.T) {
	root := doneReceiptRepo(t)
	readyNote(t)
	slotReceipt(t, root, "go test ./internal/foo", 0)
	readyNote(t)
	if g := gaps(t); len(g) != 0 {
		t.Fatalf("gap not cleared: %+v", g)
	}
}

func TestNonReadyAnnounceIsNotChecked(t *testing.T) {
	doneReceiptRepo(t)
	code, _ := execVerb(t, "announce", "repoA", "just a status", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if g := gaps(t); len(g) != 0 {
		t.Fatalf("status note was checked: %+v", g)
	}
}

// A passing test run made inside an already-held slot (a hook, a shim) must
// leave a receipt: the only run on this branch happened there.
func TestHeldSlotRunLeavesReceipt(t *testing.T) {
	root := doneReceiptRepo(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(slotHeldEnv, "1")
	// Under `commandem slot run` this inherits COMMANDEM_SLOT_CONTROL=1, and a
	// nested slotRun then wraps the runner's real fds 3-5 in os.NewFile; the
	// finalizers close them and a later nested run fails with EBADF (exit 127).
	t.Setenv("COMMANDEM_SLOT_CONTROL", "")
	if code := slotRun("hook", "", []string{"go", "test", "./internal/foo"}); code != 0 {
		t.Fatalf("slotRun exit %d", code)
	}
	if got := len(buildslot.ReadRecords(time.Time{})); got != 1 {
		t.Fatalf("want exactly one run-log record for the nested run, got %d", got)
	}
	if msg := readyNote(t); strings.Contains(msg, "receipt check") {
		t.Fatalf("held-slot run not seen as a receipt (%s): %q", root, msg)
	}
}
