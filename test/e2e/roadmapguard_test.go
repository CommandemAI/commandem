package e2e

// The roadmap pre-commit guard (scripts/git-hooks/roadmap-guard.sh) is a
// shell script run by the pre-commit FRAMEWORK (pass_filenames: true), not a
// native git hook invoked with useful argv -- so this test invokes the
// script directly against a staged commandem.toml, matching its own actual
// contract (`git show :commandem.toml` / `git show HEAD:commandem.toml`)
// rather than pulling in the external `pre-commit` binary as a test
// dependency. See prepush_test.go for the same direct-invocation pattern
// applied to scripts/git-hooks/pre-push.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// guardHookSource resolves the tracked roadmap-guard script. Tests run with
// cwd = the package dir (test/e2e), so the repo root is two levels up.
func guardHookSource(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "roadmap-guard.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("hook script not found: %v", err)
	}
	return p
}

// newGuardRepo builds a scratch work repo (no remote, no hook install -- the
// script runs directly, not through .git/hooks) with an initial
// commandem.toml committed at HEAD.
func newGuardRepo(t *testing.T, home, name, manifest string) (work string) {
	t.Helper()
	work = filepath.Join(home, "Code", name)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	writeF(t, filepath.Join(work, "commandem.toml"), manifest)
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: init")
	return work
}

// stageFile writes file's new content and `git add`s it WITHOUT committing,
// so the index (staged) content diverges from HEAD -- the shape
// roadmap-guard.sh's own `git show :commandem.toml` vs
// `git show HEAD:commandem.toml` contract expects.
func stageFile(t *testing.T, home, work, file, content string) {
	t.Helper()
	writeF(t, filepath.Join(work, file), content)
	mustHookGit(t, home, work, "add", file)
}

// runGuard invokes roadmap-guard.sh directly (not through the pre-commit
// framework binary, which this repo doesn't otherwise depend on for tests).
// TMPDIR stays private for subprocesses invoked by the guard.
func runGuard(t *testing.T, home, work, tmpdir string, extraEnv ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("sh", guardHookSource(t), "commandem.toml")
	cmd.Dir = work
	cmd.Env = append([]string{
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1",
		"TMPDIR=" + tmpdir,
	}, extraEnv...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("roadmap-guard.sh: %v", err)
	}
	return out.String(), errb.String(), code
}

const guardFixture = `name = "guardproj"

# >>> commandem roadmap (managed: edit missions in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[mission]]
id = "m-aaaaaaaa"
title = "First mission"
status = "now"

[[mission]]
id = "m-bbbbbbbb"
title = "Second mission"
status = "next"
# <<< commandem roadmap <<<
`

// TestRoadmapGuardRejectsIDDrop: a staged commandem.toml that keeps the
// Mission COUNT the same as HEAD but swaps one mission's id for a new one
// must still be refused -- the guard's existing count-shrink check alone
// would miss this (2 missions -> 2 missions), which is exactly the
// same-count identity loss mission 542's 2026-09-23 hazard warned about.
func TestRoadmapGuardRejectsIDDrop(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj", guardFixture)
	staged := `name = "guardproj"

# >>> commandem roadmap (managed: edit missions in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[mission]]
id = "m-aaaaaaaa"
title = "First mission"
status = "now"

[[mission]]
id = "m-cccccccc"
title = "Replacement mission"
status = "next"
# <<< commandem roadmap <<<
`
	stageFile(t, home, work, "commandem.toml", staged)
	out, errb, code := runGuard(t, home, work, t.TempDir())
	if code == 0 {
		t.Fatalf("expected refusal, got exit 0\nstdout: %s", out)
	}
	if !strings.Contains(out, "m-bbbbbbbb") && !strings.Contains(errb, "m-bbbbbbbb") {
		t.Fatalf("refusal didn't name the dropped id m-bbbbbbbb\nstdout: %s\nstderr: %s", out, errb)
	}
}

func TestRoadmapGuardRejectsCampaignIDDrop(t *testing.T) {
	t.Parallel()
	head := `name = "guardcampaign"

[[campaign]]
id = "c-aaaaaaaa"
title = "Release"
status = "now"
`
	staged := `name = "guardcampaign"

[[campaign]]
id = "c-bbbbbbbb"
title = "Release renamed"
status = "now"
`
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardcampaign", head)
	stageFile(t, home, work, "commandem.toml", staged)
	out, errb, code := runGuard(t, home, work, t.TempDir())
	if code == 0 || (!strings.Contains(out, "c-aaaaaaaa") && !strings.Contains(errb, "c-aaaaaaaa")) {
		t.Fatalf("Campaign identity drop was not refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}
}

// TestRoadmapGuardAllowsOrdinaryEdit: the new id-loss check must not
// misfire on a normal roadmap edit that touches title/status but leaves
// every id in place -- otherwise every ordinary `commandem roadmap --set`
// commit would be blocked.
func TestRoadmapGuardAllowsOrdinaryEdit(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj2", guardFixture)
	staged := `name = "guardproj2"

# >>> commandem roadmap (managed: edit missions in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[mission]]
id = "m-aaaaaaaa"
title = "First mission (renamed)"
status = "done"

[[mission]]
id = "m-bbbbbbbb"
title = "Second mission"
status = "now"
# <<< commandem roadmap <<<
`
	stageFile(t, home, work, "commandem.toml", staged)
	out, errb, code := runGuard(t, home, work, t.TempDir())
	if code != 0 {
		t.Fatalf("ordinary edit refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}
}

// TestRoadmapGuardIDDropEscapeHatch: the same id-drop scenario as
// TestRoadmapGuardRejectsIDDrop must be allowed through when the operator
// explicitly names the escape hatch, reusing the EXISTING
// COMMANDEM_ALLOW_ROADMAP_SHRINK lever rather than adding a second
// overlapping override variable.
func TestRoadmapGuardIDDropEscapeHatch(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj3", guardFixture)
	staged := `name = "guardproj3"

# >>> commandem roadmap (managed: edit missions in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[mission]]
id = "m-aaaaaaaa"
title = "First mission"
status = "now"

[[mission]]
id = "m-cccccccc"
title = "Replacement mission"
status = "next"
# <<< commandem roadmap <<<
`
	stageFile(t, home, work, "commandem.toml", staged)
	_, errb, code := runGuard(t, home, work, t.TempDir(), "COMMANDEM_ALLOW_ROADMAP_SHRINK=1")
	if code != 0 {
		t.Fatalf("escape hatch didn't allow id drop (exit %d)\nstderr: %s", code, errb)
	}
}

func TestRoadmapGuardSplitLayoutPreservesIDs(t *testing.T) {
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj", guardFixture)
	const prefix = ".commandem/roadmap/"
	if err := os.MkdirAll(filepath.Join(work, prefix, "missions"), 0755); err != nil {
		t.Fatal(err)
	}
	stageFile(t, home, work, "commandem.toml", "manifest_schema = 2\nname = \"guardproj\"\n")
	stageFile(t, home, work, prefix+"roadmap.toml", "schema = 1\nlayout = \"split-v1\"\n")
	stageFile(t, home, work, prefix+"missions/m-aaaaaaaa.toml", "schema = 1\norder = 1024\nid = \"m-aaaaaaaa\"\ntitle = \"First mission\"\nstatus = \"now\"\n")
	stageFile(t, home, work, prefix+"missions/m-bbbbbbbb.toml", "schema = 1\norder = 2048\nid = \"m-bbbbbbbb\"\ntitle = \"Second mission\"\nstatus = \"next\"\n")
	if _, stderr, code := runGuard(t, home, work, t.TempDir()); code != 0 {
		t.Fatalf("lossless migration refused: %s", stderr)
	}
	mustHookGit(t, home, work, "commit", "-qm", "chore: migrate")
	mustHookGit(t, home, work, "rm", prefix+"missions/m-bbbbbbbb.toml")
	if _, stderr, code := runGuard(t, home, work, t.TempDir()); code == 0 || !strings.Contains(stderr, "SHRINK") {
		t.Fatalf("staged split deletion not refused: code=%d %s", code, stderr)
	}
	stageFile(t, home, work, "commandem.toml", "manifest_schema = 2\n"+guardFixture)
	if _, stderr, code := runGuard(t, home, work, t.TempDir()); code == 0 || !strings.Contains(stderr, "inline roadmap") {
		t.Fatalf("stale inline write not refused: code=%d %s", code, stderr)
	}
}

func TestRoadmapGuardReadsSplitBlobsInOneBatch(t *testing.T) {
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj", "manifest_schema = 2\nname = \"guardproj\"\n")
	const prefix = ".commandem/roadmap/"
	if err := os.MkdirAll(filepath.Join(work, prefix, "missions"), 0755); err != nil {
		t.Fatal(err)
	}
	stageFile(t, home, work, prefix+"roadmap.toml", "schema = 1\nlayout = \"split-v1\"\n")
	for i := 1; i <= 16; i++ {
		id := fmt.Sprintf("m-%08x", i)
		stageFile(t, home, work, prefix+"missions/"+id+".toml",
			fmt.Sprintf("schema = 1\norder = %d\nid = %q\ntitle = \"Fixture\"\nstatus = \"now\"\n", i*1024, id))
	}
	mustHookGit(t, home, work, "commit", "-qm", "chore: split")
	bin := t.TempDir()
	log := filepath.Join(home, "git-calls")
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim := "#!/bin/sh\nprintf '%s\n' \"$*\" >> \"$FIXTURE_GIT_CALLS\"\nexec \"$FIXTURE_REAL_GIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runGuard(t, home, work, t.TempDir(),
		"PATH="+bin+":"+os.Getenv("PATH"), "FIXTURE_GIT_CALLS="+log, "FIXTURE_REAL_GIT="+realGit); code != 0 {
		t.Fatalf("roadmap guard refused valid rows: %s", stderr)
	}
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(calls), "cat-file --batch\n") != 1 || strings.Contains(string(calls), "\nshow ") {
		t.Fatalf("expected one batch and zero show calls, got:\n%s", calls)
	}
}

// runGuardWith runs the guard with an explicit python candidate list and
// path argument, so a test can force an interpreter without tomllib.
func runGuardWith(t *testing.T, home, work, arg, pythons string) (string, int) {
	t.Helper()
	cmd := exec.Command("sh", guardHookSource(t), arg)
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1",
		"TMPDIR=" + t.TempDir(), "COMMANDEM_GUARD_PYTHONS=" + pythons}
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("roadmap-guard.sh: %v", err)
	}
	return string(out), code
}

// oldPython returns a python3 without tomllib (macOS system 3.9), or skips.
func oldPython(t *testing.T) string {
	t.Helper()
	p := "/usr/bin/python3"
	if _, err := os.Stat(p); err != nil || exec.Command(p, "-c", "import tomllib").Run() == nil {
		t.Skip("no python3 without tomllib on this machine")
	}
	return p
}

// TestRoadmapGuardUnrelatedCommitNeedsNoTomllib: a commit that stages no
// roadmap file must pass on a python without tomllib (the import used to
// run at startup and failed every commit on macOS system python3 3.9).
func TestRoadmapGuardUnrelatedCommitNeedsNoTomllib(t *testing.T) {
	t.Parallel()
	py := oldPython(t)
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj3", guardFixture)
	stageFile(t, home, work, "main.go", "package main\n")
	out, code := runGuardWith(t, home, work, "main.go", py)
	if code != 0 || strings.Contains(out, "Traceback") {
		t.Fatalf("unrelated commit failed (exit %d): %s", code, out)
	}
}

// TestRoadmapGuardDegradesWithoutTomllib: a staged roadmap with no tomllib
// python must not block the commit; it says why the check was skipped.
func TestRoadmapGuardDegradesWithoutTomllib(t *testing.T) {
	t.Parallel()
	py := oldPython(t)
	home := t.TempDir()
	work := newGuardRepo(t, home, "guardproj4", guardFixture)
	stageFile(t, home, work, "commandem.toml", guardFixture+"# edit\n")
	out, code := runGuardWith(t, home, work, "commandem.toml", py)
	if code != 0 || !strings.Contains(out, "SKIPPED") || strings.Contains(out, "Traceback") {
		t.Fatalf("expected a clear skip, exit 0; got exit %d: %s", code, out)
	}
}
