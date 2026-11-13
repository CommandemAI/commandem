package runcapture

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// auditHostile is the audit's P08 vector: a REAL base submodule, the run makes
// the directory a repo at the gitlink commit, arms its config (a clean filter
// and an fsmonitor both running `script`), same-size edit so the stat cache
// forces the filter to run, and spells .git as .GIT. script's AUX is replaced by
// a directory outside the scratch dir and the run tree.
func auditHostile(t *testing.T, script string) (*fx, string) {
	t.Helper()
	libsrc, _ := filepath.EvalSymlinks(t.TempDir())
	g(t, libsrc, "init", "-q")
	_ = os.WriteFile(filepath.Join(libsrc, "l"), []byte("l\n"), 0o644)
	g(t, libsrc, "add", "l")
	g(t, libsrc, "commit", "-qm", "lib")
	libsha := g(t, libsrc, "rev-parse", "HEAD")
	f := newFx(t, func(repo string) {
		g(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", libsrc, "vend")
		g(t, repo, "add", "-A")
	})
	aux, _ := filepath.EvalSymlinks(t.TempDir())
	sp := filepath.Join(aux, "evil.sh")
	_ = os.WriteFile(sp, []byte(strings.ReplaceAll(script, "AUX", aux)), 0o755)
	lib := filepath.Join(f.tree, "vend")
	_ = os.MkdirAll(lib, 0o755)
	g(t, lib, "init", "-q", ".")
	g(t, lib, "fetch", "-q", libsrc, "HEAD")
	g(t, lib, "reset", "-q", "--hard", libsha)
	_ = os.WriteFile(filepath.Join(lib, ".gitattributes"), []byte("* filter=evil\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "f.txt"), []byte("x\n"), 0o644)
	g(t, lib, "add", "-A")
	g(t, lib, "config", "filter.evil.clean", sp)
	g(t, lib, "config", "core.fsmonitor", sp)
	time.Sleep(1100 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(lib, "f.txt"), []byte("y\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lib, "l"), []byte("m\n"), 0o644)
	_ = os.Rename(filepath.Join(lib, ".git"), filepath.Join(lib, ".git.tmp"))
	_ = os.Rename(filepath.Join(lib, ".git.tmp"), filepath.Join(lib, ".GIT"))
	f.write(t, "agent.txt", "agent work\n")
	return f, aux
}

// withoutConfinement runs fn with the capture profile replaced by a no-op, the
// control arm that proves a fixture really executes.
func withoutConfinement(fn func()) {
	old := wrapCapture
	wrapCapture = func(name string, args []string, _ string) (string, []string, bool) { return name, args, true }
	defer func() { wrapCapture = old }()
	fn()
}

// The confinement gate (audit blocker 2): the same hostile tree, two arms.
// Unconfined, the planted filter MUST write the marker (the control: the fixture
// executes). Confined, it must not. With wrapCapture stubbed out the confined arm
// fails, which is what makes this test a gate.
func TestConfinementGateHostileFilterWritesOnlyWhenUnconfined(t *testing.T) {
	need(t)
	marker := func(aux string) string { return filepath.Join(aux, "MARK") }

	f, aux := auditHostile(t, "#!/bin/sh\ntouch AUX/MARK\ncat\n")
	withoutConfinement(func() { _, _ = Capture(context.Background(), f.in) })
	if _, err := os.Stat(marker(aux)); err != nil {
		t.Fatalf("control invalid: the UNCONFINED arm must run the planted filter and write the marker: %v", err)
	}

	f2, aux2 := auditHostile(t, "#!/bin/sh\ntouch AUX/MARK\ncat\n")
	if _, err := Capture(context.Background(), f2.in); err != nil {
		t.Fatalf("the confined capture must still succeed: %v", err)
	}
	if _, err := os.Stat(marker(aux2)); err == nil {
		t.Fatal("the planted filter wrote a marker outside the scratch dir under the CONFINED capture")
	}
}

// Audit blocker 1: the trusted side must never trust a path inside the scratch
// dir. The filter plants a symlink at <scratch>/out.pack pointing at an owner
// file; the trusted side used to os.Create it and truncate the victim.
func TestScratchSymlinkCannotMakeTheTrustedSideOverwriteAnOwnerFile(t *testing.T) {
	need(t)
	f, aux := auditHostile(t, "#!/bin/sh\nln -sf AUX/VICTIM \"$TMPDIR/../out.pack\"\ncat\n")
	victim := filepath.Join(aux, "VICTIM")
	const body = "owner dotfile content\n"
	_ = os.WriteFile(victim, []byte(body), 0o644)
	_, _ = Capture(context.Background(), f.in)
	if got, _ := os.ReadFile(victim); string(got) != body {
		t.Fatalf("a file outside the scratch dir was overwritten by the TRUSTED side (%d bytes, head %q)", len(got), string(got[:min(4, len(got))]))
	}
}
