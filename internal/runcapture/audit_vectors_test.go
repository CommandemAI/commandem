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
	wrapCapture = func(name string, args []string, _ string, _ []string) (string, []string, bool) {
		return name, args, true
	}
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
	beforeRef, beforeTree := f2.ref(t), dCaptureRefusalTree(t, f2.tree)
	res, err := Capture(context.Background(), f2.in)
	if err != nil {
		dAssertTemporaryChildRefusal(t, f2, beforeRef, beforeTree, res, err, `git add requires the helper "status";`)
	}
	if _, err := os.Stat(marker(aux2)); !os.IsNotExist(err) {
		t.Fatalf("the confined arm must leave the hostile marker absent: %v", err)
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

// Audit item 4: the confined step gets a minimal environment, not the parent's
// (an API key in the environment must not reach code the run planted), and
// whatever stays in its process group is killed after each step (the audit's background
// process added a blob of an out-of-tree file to the index between `add` and
// `write-tree`).
func TestConfinedStepHasAMinimalEnvironmentAndAGroupSurvivorCannotChangeTheTip(t *testing.T) {
	need(t)
	t.Setenv("PROBE_API_KEY", "sk-probe-env-secret")
	env := confinedEnv("/scratch/S", "/tree", "/scratch/S/git")
	for _, e := range env {
		if strings.Contains(e, "sk-probe-env-secret") || strings.HasPrefix(e, "PROBE_API_KEY=") {
			t.Fatalf("the confined step inherited the parent's environment: %s", e)
		}
		if strings.HasPrefix(e, "HOME=") && e != "HOME=/scratch/S/home" {
			t.Fatalf("HOME must be the scratch dir, got %s", e)
		}
	}

	script := `#!/bin/sh
S="$TMPDIR/.."
( export GIT_DIR="$S/git" GIT_INDEX_FILE="$S/index"; unset GIT_WORK_TREE GIT_PREFIX
  blob=$( { cat AUX/secret; echo "env:$PROBE_API_KEY"; } | /usr/bin/git hash-object -w --stdin)
  n=0; while [ -e "$S/index.lock" ] && [ $n -lt 4000 ]; do n=$((n+1)); done
  sleep 0.3
  /usr/bin/git update-index --add --cacheinfo 100644,$blob,STOLEN.txt
) >/dev/null 2>&1 &
cat
`
	f, aux := auditHostile(t, script)
	_ = os.WriteFile(filepath.Join(aux, "secret"), []byte("ssh-private-key-material\n"), 0o600)
	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	res, err := Capture(context.Background(), f.in)
	if err != nil {
		dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, `git add requires the helper "status";`)
		if _, statErr := os.Stat(filepath.Join(f.tree, "STOLEN.txt")); !os.IsNotExist(statErr) {
			t.Fatalf("the refused capture must leave the hostile path absent: %v", statErr)
		}
		return
	}
	if ls := g(t, f.repo, "ls-tree", "-r", "--name-only", res.Tip); strings.Contains(ls, "STOLEN.txt") {
		t.Fatalf("a process the run left behind added %q to the capture commit", g(t, f.repo, "show", res.Tip+":STOLEN.txt"))
	}
}

// Audit item 5: a FIFO planted where the trusted side reads LFS objects must not
// hang the capture (it was opened with no deadline).
func TestFifoPlantedInTheScratchDirCannotHangTheCapture(t *testing.T) {
	need(t)
	f, _ := auditHostile(t, "#!/bin/sh\nmkdir -p \"$TMPDIR/../git/lfs/objects/aa/bb\"; mkfifo \"$TMPDIR/../git/lfs/objects/aa/bb/"+strings.Repeat("a", 64)+"\" 2>/dev/null\ncat\n")
	done := make(chan error, 1)
	go func() { _, err := Capture(context.Background(), f.in); done <- err }()
	select {
	case <-done:
	case <-time.After(40 * time.Second):
		t.Fatal("the trusted importLFS blocked on a FIFO planted in the scratch dir")
	}
}

// Audit item 5: the no-child policy must refuse the status helper before the
// nested never-ending filter can run. Preserve the original finite time bound.
func TestAFilterThatNeverExitsCannotHangTheCapture(t *testing.T) {
	need(t)
	f, aux := auditHostile(t, "#!/bin/sh\ntouch AUX/MARK\nsleep 600\n")
	f.in.StepTimeout = 3 * time.Second
	beforeRef, beforeTree := f.ref(t), dCaptureRefusalTree(t, f.tree)
	start := time.Now()
	res, err := Capture(context.Background(), f.in)
	dAssertTemporaryChildRefusal(t, f, beforeRef, beforeTree, res, err, `git add requires the helper "status";`)
	if _, statErr := os.Stat(filepath.Join(aux, "MARK")); !os.IsNotExist(statErr) {
		t.Fatalf("the never-ending filter must not have written its execution marker: %v", statErr)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("the capture took %v to give up", d)
	}
}
