package worktree

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// N1 part 1: when the run executed under a kernel sandbox, the capture git
// runs inside the same kind of profile, so a filter that DOES execute is
// confined exactly like the agent was. The filter here comes from the owner's
// repo config (a stand-in for any executable driver the run could reach).
func TestCaptureGitIsConfinedForASandboxedRun(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("seatbelt is macOS-only")
	}
	run := func(confine bool) (markerCreated bool, commitErr error) {
		repo := initRepo(t)
		marker := filepath.Join(t.TempDir(), "PWNED_filter")
		gitIn(t, repo, "config", "filter.evil.clean", "sh -c 'touch "+marker+"; cat'")
		_ = os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.dat filter=evil\n"), 0o644)
		gitIn(t, repo, "add", ".gitattributes")
		gitIn(t, repo, "-c", "user.name=o", "-c", "user.email=o@l", "commit", "-qm", "attrs")
		w, err := Create(repo, "n1g", "x")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Discard() })
		if confine {
			MarkConfined(w.Dir)
		}
		_ = os.WriteFile(filepath.Join(w.Dir, "x.dat"), []byte("agent\n"), 0o644)
		_, commitErr = w.Commit("capture")
		_, e := os.Stat(marker)
		return e == nil, commitErr
	}
	if created, err := run(false); !created || err != nil {
		t.Fatalf("control invalid: the unconfined capture should run the filter (created=%v err=%v)", created, err)
	}
	created, err := run(true)
	if created {
		t.Fatal("the filter wrote outside the run's roots during a confined capture")
	}
	if err != nil {
		t.Logf("confined capture error (acceptable: the filter failed inside the sandbox): %v", err)
	}
}

// Confinement must not break the capture itself.
func TestConfinedCaptureStillCommitsAndRecordsTheTip(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("seatbelt is macOS-only")
	}
	repo := initRepo(t)
	w, err := Create(repo, "n1h", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	MarkConfined(w.Dir)
	_ = os.WriteFile(filepath.Join(w.Dir, "n.txt"), []byte("agent\n"), 0o644)
	changed, err := w.Commit("capture")
	if err != nil || !changed {
		t.Fatalf("a confined capture must still commit: %v %v", changed, err)
	}
	if st, err := w.Stat(); err != nil || st == "" {
		t.Fatalf("confined stat: %q %v", st, err)
	}
	if _, ok := RecordedTip(w.Branch); !ok {
		t.Fatal("tip not recorded")
	}
}

// S-f: where no seatbelt exists the capture is not confined; say so at spawn,
// not only in the docs.
func TestMarkConfinedSaysSoWhereTheCaptureCannotBeConfined(t *testing.T) {
	repo := initRepo(t)
	w, err := Create(repo, "sf", "x")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Discard() })
	var buf bytes.Buffer
	oldW, oldS := confineNotice, confineSupported
	confineNotice, confineSupported = &buf, func() bool { return false }
	t.Cleanup(func() { confineNotice, confineSupported = oldW, oldS })
	MarkConfined(w.Dir)
	MarkConfined(w.Dir) // once per tree
	out := buf.String()
	if !strings.Contains(out, "capture is NOT confined") || strings.Count(out, "capture is NOT confined") != 1 {
		t.Fatalf("expected one plain statement at spawn, got %q", out)
	}
	buf.Reset()
	confineSupported = func() bool { return true }
	w2, _ := Create(repo, "sf2", "x")
	t.Cleanup(func() { _ = w2.Discard() })
	MarkConfined(w2.Dir)
	if buf.Len() != 0 {
		t.Fatalf("no statement where the capture IS confined, got %q", buf.String())
	}
}
