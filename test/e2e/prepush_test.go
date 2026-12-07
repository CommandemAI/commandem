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

// TestPrePushScrubsGitEnv pins the hook's environment sanitation (the
// git-metadata corruption postmortem, 2026-08-13). git exports an ABSOLUTE
// GIT_DIR to pre-push hooks -- for a worktree push, the worktree's private
// gitdir -- and everything the hook delegates to inherits it. Absolute
// GIT_DIR overrides -C discovery, so a delegated test suite's fixture `git
// init --bare` / `git config` / `git add -A` operated on the REAL repo:
// core.bare=true in the shared config, a fixture identity replacing the
// author, the pushing worktree's index phantom-staged as deleted. This test
// pushes from a linked worktree through the REAL hook into a stub
// `pre-commit` that (a) records its GIT_* environment and (b) runs those
// exact fixture shapes -- then asserts the environment arrived scrubbed and
// the repo's metadata survived untouched.
func TestPrePushScrubsGitEnv(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "scrubproj", "") // chore pushes pass the binding
	wt := filepath.Join(home, "Code", "scrubproj-wt")
	mustHookGit(t, home, work, "worktree", "add", "-q", "-b", "wtbranch", wt)

	// Delegate preconditions, evaluated at the WORKTREE top (hook cwd for a
	// worktree push): a config naming the pre-push stage + `pre-commit` on
	// PATH. The stub stands in for the framework.
	writeF(t, filepath.Join(wt, ".pre-commit-config.yaml"),
		"# stub config; the hook greps for the literal below\n# stages: [pre-push]\n")
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(home, "hookenv.txt")
	stub := "#!/bin/sh\n" +
		"env | grep '^GIT_' > '" + envFile + "' || true\n" +
		"FIX=$(mktemp -d)\n" +
		"trap 'rm -rf \"$FIX\"' EXIT\n" + // this stub leaked one tmp.* folder per run
		"mkdir -p \"$FIX/bare\" && git -C \"$FIX/bare\" init --bare -q\n" +
		"mkdir -p \"$FIX/repo\" && git -C \"$FIX/repo\" init -q " +
		"&& git -C \"$FIX/repo\" config user.email fixture@example.com " +
		"&& git -C \"$FIX/repo\" config user.name fixture " +
		"&& echo x > \"$FIX/repo/fixturefile\" && git -C \"$FIX/repo\" add -A\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "pre-commit"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	commitFile(t, home, wt, "w.txt", "w", "chore: worktree work")
	cmd := exec.Command("git", "push", "-q", "origin", "wtbranch")
	cmd.Dir = wt
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=" + binDir + ":" + os.Getenv("PATH"),
		"GIT_CONFIG_NOSYSTEM=1",
	}
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("worktree push failed: %v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
	}

	// (a) The stub ran and saw a scrubbed environment: no repo-pinning GIT_*
	// reached the delegate. (GIT_CONFIG_NOSYSTEM is ours, tolerated.)
	envBytes, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("stub pre-commit never ran (no env capture): %v", err)
	}
	for _, banned := range []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=",
		"GIT_OBJECT_DIRECTORY=", "GIT_COMMON_DIR="} {
		if strings.Contains(string(envBytes), banned) {
			t.Errorf("hook leaked %s to its delegate:\n%s", banned, string(envBytes))
		}
	}
	// (b) The shared config survived the fixture shapes.
	if o, _, _ := hookGit(t, home, work, nil, "config", "core.bare"); strings.TrimSpace(o) == "true" {
		t.Error("fixture `git init --bare` under the hook re-bared the real repo (core.bare=true)")
	}
	if o, _, _ := hookGit(t, home, work, nil, "config", "user.name"); strings.TrimSpace(o) != "t" {
		t.Errorf("fixture identity replaced the repo's user.name: %q (want t)", strings.TrimSpace(o))
	}
	// (c) The pushing worktree's index survived the fixture `git add -A`.
	if o, _, _ := hookGit(t, home, wt, nil, "status", "--porcelain"); strings.TrimSpace(o) != "" {
		t.Errorf("worktree index dirtied by the hooked fixture add:\n%s", o)
	}
}

func TestPrePushRoadmapBinding(t *testing.T) {
	t.Parallel()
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
		"Mission: <N>",
		"Ticket: <repo>#<issue>",
		"COMMANDEM_SKIP_ROADMAP_CHECK=1",
	} {
		if !strings.Contains(errb, want) {
			t.Errorf("refusal stderr missing %q\nstderr: %s", want, errb)
		}
	}

	// (2) same push after a legacy [[phase]] edit lands in the same push -> passes
	// (the aggregate outgoing diff now touches the managed block).
	touched := strings.Replace(prePushManifest, `  status = "next"`, `  status = "now"`, 1)
	commitFile(t, home, work, "commandem.toml", touched, "chore: roadmap")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push WITH Mission-block edit refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (3) `Mission: N` trailer naming a real Mission -> passes.
	writeF(t, filepath.Join(work, "widget.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add widget\n\nMission: 2")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with valid Mission trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (3a) The deprecated `Phase: N` trailer remains an accepted input alias.
	writeF(t, filepath.Join(work, "legacy-widget.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add legacy widget\n\nPhase: 2")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with legacy Phase trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (3b) `Ticket: <anything>#<n>` trailer naming a PROMOTED phase's issue
	// number (manifest: phase 2 carries issue = 7) -> passes. This is the
	// demo-capstone case: a prepare-commit-msg auto-stamp emits Ticket:
	// trailers, and the gate must accept the issue-number form.
	writeF(t, filepath.Join(work, "sprocket.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add sprocket\n\nTicket: example-org/private-repo#7")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with valid Ticket trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// (4) trailer naming a NONEXISTENT Mission -> refused, and the refusal
	// says which trailer was bad (no dead ends: name the actual problem).
	writeF(t, filepath.Join(work, "doohickey.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "fix: doohickey\n\nMission: 99")
	_, errb, code = hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("push with nonexistent Mission trailer was ACCEPTED; want refused")
	}
	if !strings.Contains(errb, "'Mission: 99' names no existing Mission") {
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
	if !strings.Contains(errb, "'Ticket: ...#42' matches no promoted Mission's issue number") {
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
	t.Parallel()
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

// prePushIDManifest carries stable Mission ids (`id = "m-..."`), the form
// agents now cite in commit trailers because 1-based positions shift when
// Missions are added or moved.
const prePushIDManifest = `name = "hookidproj"

# >>> commandem roadmap (managed: edit phases in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[mission]]
  id = "m-1a2b3c4d"
  title = "First mission"
  status = "now"
# <<< commandem roadmap <<<
`

// TestPrePushRoadmapBindingMissionID: a `Mission: m-<id>` (or `Mission-ID:`)
// trailer naming a Mission that exists by stable id satisfies the gate, and
// an unknown id is refused with the id named. Trigger: 2026-10-20 a push of
// two feat commits carrying `Mission: m-5289c6cc` / `Mission: m-b68983ca`
// (both real) was refused because only numeric positions were parsed.
func TestPrePushRoadmapBindingMissionID(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "hookidproj", prePushIDManifest)

	writeF(t, filepath.Join(work, "gizmo.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add gizmo\n\nMission: m-1a2b3c4d")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with a real Mission id trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	writeF(t, filepath.Join(work, "gadget.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "feat: add gadget\n\nMission-ID: m-1a2b3c4d")
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("feat push with a Mission-ID trailer refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	writeF(t, filepath.Join(work, "sprocket.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "fix: sprocket\n\nMission: m-deadbeef")
	_, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("push with an unknown Mission id was ACCEPTED; want refused")
	}
	if !strings.Contains(errb, "m-deadbeef") {
		t.Errorf("refusal does not name the unknown id\nstderr: %s", errb)
	}
}

func seedSplitHookRoadmap(t *testing.T, home, repo string) {
	t.Helper()
	const dir = ".commandem/roadmap/"
	if err := os.MkdirAll(filepath.Join(repo, dir, "missions"), 0755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), "manifest_schema = 2\nname = \"hookproj\"\n")
	writeF(t, filepath.Join(repo, dir, "roadmap.toml"), "schema = 1\nlayout = \"split-v1\"\n")
	writeF(t, filepath.Join(repo, dir, "missions/m-aaaaaaaa.toml"),
		"schema = 1\norder = 2048\nid = \"m-aaaaaaaa\"\ntitle = \"Later current task\"\nstatus = \"now\"\nissue = 99\n")
	writeF(t, filepath.Join(repo, dir, "missions/m-bbbbbbbb.toml"),
		"schema = 1\norder = 1024\nid = \"m-bbbbbbbb\"\ntitle = \"First current task\"\nstatus = \"now\"\nissue = 12\n")
	mustHookGit(t, home, repo, "add", "-A")
	mustHookGit(t, home, repo, "commit", "-qm", "chore: split roadmap\n\nMission: m-aaaaaaaa\nMission: m-bbbbbbbb")
}

func TestPrePushSplitRoadmapBinding(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "hookproj", prePushManifest)
	seedSplitHookRoadmap(t, home, work)
	mustHookGit(t, home, work, "push", "-q", "origin", "main")
	commitFile(t, home, work, "change.go", "package main\n", "fix: unbound")
	if _, stderr, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code == 0 ||
		!strings.Contains(stderr, "roadmap-commit binding") {
		t.Fatalf("unbound split push was not refused: exit=%d %s", code, stderr)
	}
	mustHookGit(t, home, work, "commit", "--amend", "-qm", "fix: split stable binding\n\nMission: m-bbbbbbbb")
	mustHookGit(t, home, work, "push", "-q", "origin", "main")
	commitFile(t, home, work, "numeric.go", "package main\n", "fix: split ordinal binding\n\nMission: 2")
	mustHookGit(t, home, work, "push", "-q", "origin", "main")
	commitFile(t, home, work, "ticket.go", "package main\n", "fix: split ticket binding\n\nTicket: project#12")
	mustHookGit(t, home, work, "push", "-q", "origin", "main")

	commitFile(t, home, work, "roadwork.go", "package main\n", "fix: change tracked by roadmap file")
	stageFile(t, home, work, ".commandem/roadmap/missions/m-bbbbbbbb.toml",
		"schema = 1\norder = 1024\nid = \"m-bbbbbbbb\"\ntitle = \"First current task\"\nstatus = \"done\"\nissue = 12\n")
	mustHookGit(t, home, work, "commit", "-qm", "chore: roadmap\n\nMission: m-bbbbbbbb")
	mustHookGit(t, home, work, "push", "-q", "origin", "main")
}

func TestPrePushRejectsWrongExistingMissionTrailer(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "hookproj", prePushManifest)
	seedSplitHookRoadmap(t, home, work)
	mustHookGit(t, home, work, "push", "-q", "origin", "main")

	mission := ".commandem/roadmap/missions/m-aaaaaaaa.toml"
	commitFile(t, home, work, mission,
		"schema = 1\norder = 2048\nid = \"m-aaaaaaaa\"\ntitle = \"Updated task\"\nstatus = \"now\"\nissue = 99\n",
		"docs(roadmap): update task\n\nMission: m-bbbbbbbb")
	_, stderr, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	if code == 0 || !strings.Contains(stderr, "expected: Mission: m-aaaaaaaa") {
		t.Fatalf("wrong existing Mission trailer: exit=%d stderr=%s", code, stderr)
	}

	mustHookGit(t, home, work, "commit", "--amend", "-qm", "docs(roadmap): update task\n\nMission: m-aaaaaaaa")
	mustHookGit(t, home, work, "push", "-q", "origin", "main")
}
