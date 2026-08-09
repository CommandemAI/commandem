package e2e

// The pre-push roadmap-commit binding hook (scripts/git-hooks/pre-push) is a
// shell script driven by git's pre-push stdin protocol -- exactly the kind of
// wiring a Go unit test cannot see. So it is proven here the way the repo
// means it: a hermetic scratch repo + scratch BARE remote in a temp HOME,
// the REAL hook installed into .git/hooks, real `git push` invocations, and
// assertions on refusal text / exit codes. No commandem binary is involved:
// the hook is dependency-free by design and must stay provable that way.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// prePushHookSource resolves the tracked hook script. Tests run with cwd =
// the package dir (test/e2e), so the repo root is two levels up.
func prePushHookSource(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("hook script not found: %v", err)
	}
	return p
}

// hookGit runs git in dir with a minimal deterministic env (temp HOME so no
// user gitconfig -- e.g. a global core.hooksPath -- can leak in), plus extra
// env for the escape-hatch case. The hook inherits this env from git.
func hookGit(t *testing.T, home, dir string, extra []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append([]string{
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1",
	}, extra...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

func mustHookGit(t *testing.T, home, dir string, args ...string) {
	t.Helper()
	if out, errb, code := hookGit(t, home, dir, nil, args...); code != 0 {
		t.Fatalf("git %v exited %d\nstdout: %s\nstderr: %s", args, code, out, errb)
	}
}

const prePushManifest = `name = "hookproj"

# >>> commandem roadmap (managed: edit phases in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[phase]]
  title = "First phase"
  status = "now"

[[phase]]
  title = "Second phase"
  status = "next"
  issue = 7
# <<< commandem roadmap <<<
`

// newHookRepo builds a scratch work repo (with the manifest when given) + a
// scratch bare remote, installs the real pre-push hook, and pushes the
// initial chore commit so later pushes exercise the remote_sha != zero path.
func newHookRepo(t *testing.T, home, name, manifest string) (work string) {
	t.Helper()
	work = filepath.Join(home, "Code", name)
	bare := filepath.Join(home, "Code", name+"-remote.git")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, bare, "init", "-q", "--bare", "-b", "main")
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	mustHookGit(t, home, work, "remote", "add", "origin", bare)
	if manifest != "" {
		writeF(t, filepath.Join(work, "commandem.toml"), manifest)
	}
	writeF(t, filepath.Join(work, "main.go"), "package main\nfunc main() {}\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: init")

	src, err := os.ReadFile(prePushHookSource(t))
	if err != nil {
		t.Fatal(err)
	}
	hookDir := filepath.Join(work, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hookDir, "pre-push"), src, 0o755); err != nil {
		t.Fatal(err)
	}

	// Initial push runs the hook too: a chore-only push must pass, and it
	// gives the remote a main ref so later pushes take the sha..sha range.
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("initial chore push refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}
	return work
}

func commitFile(t *testing.T, home, work, file, content, msg string) {
	t.Helper()
	writeF(t, filepath.Join(work, file), content)
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", msg)
}

func TestPrePushRoadmapBinding(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "hookproj", prePushManifest)

	// (1) feat commit, no roadmap touch, no trailer -> REFUSED, with the
	// no-dead-ends fix text: offending commit named, exact fix commands,
	// trailer alternative, escape hatch.
	commitFile(t, home, work, "gadget.go", "package main\n", "feat: add gadget")
	_, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("feat push with no roadmap touch was ACCEPTED; want refused")
	}
	for _, want := range []string{
		"roadmap-commit binding",
		"feat: add gadget",
		"commandem roadmap hookproj --set",
		"--add",
		"Phase: <N>",
		"Ticket: <repo>#<issue>",
		"COMMANDEM_SKIP_ROADMAP_CHECK=1",
	} {
		if !strings.Contains(errb, want) {
			t.Errorf("refusal stderr missing %q\nstderr: %s", want, errb)
		}
	}

	// (2) same push after a [[phase]] edit lands in the same push -> passes
	// (the aggregate outgoing diff now touches the managed block).
	touched := strings.Replace(prePushManifest, `  status = "next"`, `  status = "now"`, 1)
	commitFile(t, home, work, "commandem.toml", touched, "chore: roadmap")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push WITH phase-block edit refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (3) `Phase: N` trailer naming a real phase -> passes.
	writeF(t, filepath.Join(work, "widget.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add widget\n\nPhase: 2")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with valid Phase trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (3b) `Ticket: <anything>#<n>` trailer naming a PROMOTED phase's issue
	// number (manifest: phase 2 carries issue = 7) -> passes. This is the
	// mids-capstone case: a prepare-commit-msg auto-stamp emits Ticket:
	// trailers, and the gate must accept the issue-number form.
	writeF(t, filepath.Join(work, "sprocket.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add sprocket\n\nTicket: example-org/private-repo#7")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with valid Ticket trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (4) trailer naming a NONEXISTENT phase -> refused, and the refusal
	// says which trailer was bad (no dead ends: name the actual problem).
	writeF(t, filepath.Join(work, "doohickey.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "fix: doohickey\n\nPhase: 99")
	_, errb, code = hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("push with nonexistent Phase trailer was ACCEPTED; want refused")
	}
	if !strings.Contains(errb, "'Phase: 99' names no existing phase") {
		t.Errorf("refusal stderr does not name the bad trailer\nstderr: %s", errb)
	}

	// (4b) Ticket trailer naming an UNPROMOTED issue number -> still
	// refused, named specifically.
	writeF(t, filepath.Join(work, "gizmo.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "fix: gizmo\n\nTicket: example-org/private-repo#42")
	_, errb, code = hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("push with unpromoted Ticket number was ACCEPTED; want refused")
	}
	if !strings.Contains(errb, "'Ticket: ...#42' matches no promoted phase's issue number") {
		t.Errorf("refusal stderr does not name the bad ticket\nstderr: %s", errb)
	}

	// (7) escape hatch: COMMANDEM_SKIP_ROADMAP_CHECK=1 pushes the same bad
	// state, with a one-line disclosure on stderr.
	_, errb, code = hookGit(t, home, work,
		[]string{"COMMANDEM_SKIP_ROADMAP_CHECK=1"}, "push", "-q", "origin", "main")
	if code != 0 {
		t.Fatalf("escape-hatch push refused (exit %d)\nstderr: %s", code, errb)
	}
	if !strings.Contains(errb, "SKIPPED (COMMANDEM_SKIP_ROADMAP_CHECK=1)") {
		t.Errorf("escape hatch did not disclose on stderr\nstderr: %s", errb)
	}

	// (5) chore/docs-only push -> passes untouched.
	commitFile(t, home, work, "README.md", "# hookproj\n", "docs: readme")
	commitFile(t, home, work, "notes.txt", "notes\n", "chore: notes")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("docs/chore-only push refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}
}

func TestPrePushRoadmapBindingNoManifest(t *testing.T) {
	// (6) a repo with NO manifest passes silently, feat commits and all --
	// the hook must be fleet-distributable to repos commandem doesn't manage.
	home := t.TempDir()
	work := newHookRepo(t, home, "bare-proj", "")
	commitFile(t, home, work, "gadget.go", "package main\n", "feat: add gadget")
	out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code != 0 {
		t.Fatalf("feat push in manifest-less repo refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}
	if strings.Contains(errb, "roadmap-commit binding") {
		t.Errorf("manifest-less repo was not silent\nstderr: %s", errb)
	}
}
