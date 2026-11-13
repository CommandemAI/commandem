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
