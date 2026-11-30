package stashguard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const ownerSession = "sess-owner-1111"
const otherSession = "sess-caller-2222"

// ownerEnv is a hermetic environment for real git: no inherited GIT_*
// variables, a fixed identity, and the caller's session.
func ownerEnv(shimDir, session string, extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k := strings.SplitN(kv, "=", 2)[0]
		if strings.HasPrefix(k, "GIT_") || k == "COMMANDEM_SESSION_ID" || k == "CLAUDE_CODE_SESSION_ID" ||
			k == "COMMANDEM_WORKBENCH_OVERRIDE" || k == "COMMANDEM_SKIP_ROADMAP_CHECK" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if session != "" {
		env = append(env, "CLAUDE_CODE_SESSION_ID="+session)
	}
	env = append(env, extra...)
	return PrependPATH(append(env, "PATH="+shimDir+":"+os.Getenv("PATH")))
}

func runGit(t *testing.T, dir string, env []string, args ...string) (string, string, int) {
	t.Helper()
	// Run the shim by absolute path: exec resolves a bare "git" through the
	// test process's PATH, not cmd.Env.
	cmd := exec.Command(filepath.Join(binDir(), binName), args...)
	cmd.Dir = dir
	cmd.Env = env
	var so, se strings.Builder
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return so.String(), se.String(), code
}

// fakeCommandem installs a "commandem" script in a fresh directory placed
// first on PATH for this test. It appends its argv to calls.log and prints
// stderr text then exits with rc. rc < 0 installs nothing (binary absent).
func fakeCommandem(t *testing.T, rc int, stderr string) (calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls.log")
	if rc >= 0 {
		body := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> %q\nprintf '%%s\\n' %q >&2\nexit %d\n", calls, stderr, rc)
		if err := os.WriteFile(filepath.Join(dir, "commandem"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Keep the real commandem (if any) out of the way.
	t.Setenv("PATH", dir+":/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin")
	return calls
}

func readCalls(t *testing.T, calls string) []string {
	b, err := os.ReadFile(calls)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

const holderText = "commandem: workbench claude-4 is held by claude session sess-owner-1111 tab T1; run commandem workbench take"

// workbenchFixture builds a base repo and a linked worktree named like a
// pooled workbench. Ownership is decided by the (fake) verb, not by files.
func workbenchFixture(t *testing.T) (shimDir, wt string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", "")
	t.Setenv(DisableEnv, "")
	t.Setenv(realGitEnvOverride, "")
	dir, err := Dir()
	if err != nil || dir == "" {
		t.Fatalf("Dir() = %q, %v", dir, err)
	}
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	base := filepath.Join(root, "Commandem")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	env := ownerEnv(dir, "")
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if _, se, c := runGit(t, base, env, a...); c != 0 {
			t.Fatalf("git %v: %s", a, se)
		}
	}
	wt = filepath.Join(root, "worktrees", "commandem-claude-4")
	if _, se, c := runGit(t, base, env, "worktree", "add", "-q", "-b", "agent/claude-4", wt); c != 0 {
		t.Fatalf("worktree add: %s", se)
	}
	return dir, wt
}

func currentBranch(t *testing.T, wt string, env []string) string {
	out, _, _ := runGit(t, wt, env, "rev-parse", "--abbrev-ref", "HEAD")
	return strings.TrimSpace(out)
}

func TestOwnsExit1SwitchRefusedNamingHolder(t *testing.T) {
	shim, wt := workbenchFixture(t)
	calls := fakeCommandem(t, 1, holderText)
	env := ownerEnv(shim, otherSession)
	_, se, code := runGit(t, wt, env, "switch", "-c", "x")
	if code == 0 {
		t.Fatalf("switch in another lane's workbench passed; stderr=%s", se)
	}
	for _, want := range []string{"Do not change files in another lane's workbench", holderText, "workbench take", "COMMANDEM_WORKBENCH_OVERRIDE=1"} {
		if !strings.Contains(se, want) {
			t.Errorf("refusal missing %q: %s", want, se)
		}
	}
	if b := currentBranch(t, wt, env); b != "agent/claude-4" {
		t.Errorf("branch moved to %q", b)
	}
	if got := readCalls(t, calls); len(got) == 0 || got[0] != "workbench owns --dir "+wt {
		t.Errorf("verb calls = %q, want --dir %s", got, wt)
	}
	// The -C form is caught the same way, from outside the worktree, and the
	// -C directory is what the verb is asked about.
	_, _, code = runGit(t, t.TempDir(), env, "-C", wt, "checkout", "-b", "y")
	if code == 0 {
		t.Errorf("git -C <wt> checkout -b passed")
	}
	got := readCalls(t, calls)
	if last := got[len(got)-1]; last != "workbench owns --dir "+wt {
		t.Errorf("-C call = %q, want --dir %s", last, wt)
	}
	_, _, code = runGit(t, wt, env, "checkout", "--", "nothing")
	if code == 0 {
		t.Errorf("checkout -- <path> passed")
	}
}

func TestOwnsExit0SwitchPasses(t *testing.T) {
	shim, wt := workbenchFixture(t)
	fakeCommandem(t, 0, "")
	env := ownerEnv(shim, ownerSession)
	if _, se, code := runGit(t, wt, env, "switch", "-c", "x"); code != 0 {
		t.Fatalf("owner switch refused: %s", se)
	}
}

func TestOwnsNonRefusalStatusesPass(t *testing.T) {
	for name, rc := range map[string]int{"bad usage": 2, "unknown verb on older binary": 2, "killed": 137, "not found": 127, "missing binary": -1} {
		t.Run(name, func(t *testing.T) {
			shim, wt := workbenchFixture(t)
			fakeCommandem(t, rc, "commandem: unknown flag: --dir")
			env := ownerEnv(shim, otherSession)
			if _, se, code := runGit(t, wt, env, "switch", "-c", "x"); code != 0 {
				t.Fatalf("rc %d should pass, got refusal: %s", rc, se)
			}
		})
	}
}

func TestOverrideDisclosedLoggedAndPasses(t *testing.T) {
	shim, wt := workbenchFixture(t)
	fakeCommandem(t, 1, holderText)
	env := ownerEnv(shim, otherSession, "COMMANDEM_WORKBENCH_OVERRIDE=1")
	_, se, code := runGit(t, wt, env, "switch", "-c", "x")
	if code != 0 {
		t.Fatalf("override did not pass: %s", se)
	}
	if !strings.Contains(se, "WORKBENCH OVERRIDE") || !strings.Contains(se, "sess-owner-1111") {
		t.Errorf("override not disclosed on stderr: %s", se)
	}
	if b := currentBranch(t, wt, env); b != "x" {
		t.Errorf("override switch did not happen, branch %q", b)
	}
	logb, _ := os.ReadFile(logPath())
	if n := strings.Count(string(logb), "workbench-override"); n != 1 {
		t.Errorf("want exactly one override log line, got %d: %s", n, logb)
	}
}

func TestOwnsDestructiveCommandsRefused(t *testing.T) {
	shim, wt := workbenchFixture(t)
	fakeCommandem(t, 1, holderText)
	env := ownerEnv(shim, otherSession)
	for _, args := range [][]string{
		{"reset", "--hard"},
		{"reset", "--hard", "HEAD~0"},
		{"clean", "-fd"},
		{"clean", "--force"},
		{"restore", "file.txt"},
		{"restore", "--worktree", "--staged", "file.txt"},
	} {
		if _, se, code := runGit(t, wt, env, args...); code == 0 || !strings.Contains(se, "another lane's workbench") {
			t.Errorf("git %v not refused (code %d): %s", args, code, se)
		}
	}
}

// Read-only and index-only forms never consult the verb at all.
func TestReadOnlyCommandsNeverCallVerb(t *testing.T) {
	shim, wt := workbenchFixture(t)
	calls := fakeCommandem(t, 1, holderText)
	env := ownerEnv(shim, otherSession)
	for _, args := range [][]string{
		{"status"}, {"log", "--oneline"}, {"diff"}, {"branch", "--show-current"},
		{"reset", "--soft", "HEAD"}, {"reset"}, {"clean", "-n"}, {"restore", "--staged", "file.txt"},
	} {
		_, se, _ := runGit(t, wt, env, args...)
		if strings.Contains(se, "another lane's workbench") {
			t.Errorf("git %v wrongly refused: %s", args, se)
		}
	}
	if got := readCalls(t, calls); len(got) != 0 {
		t.Errorf("verb called for read-only commands: %q", got)
	}
}

func repoRootFile(t *testing.T, rel string) string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "..", rel)
}

// pushFixture is a repo with a bare remote and an installed pre-push hook.
func pushFixture(t *testing.T, hookBody string) (shim, repo, remote string) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv(DisableEnv, "")
	t.Setenv(realGitEnvOverride, "")
	shim, err := Dir()
	if err != nil || shim == "" {
		t.Fatalf("Dir() = %q, %v", shim, err)
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	repo = filepath.Join(root, "repo")
	remote = filepath.Join(root, "remote.git")
	env := ownerEnv(shim, "")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, se, c := runGit(t, root, env, "init", "-q", "--bare", remote); c != 0 {
		t.Fatal(se)
	}
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"remote", "add", "origin", remote}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		if _, se, c := runGit(t, repo, env, a...); c != 0 {
			t.Fatalf("git %v: %s", a, se)
		}
	}
	hook := filepath.Join(repo, ".git", "hooks", "pre-push")
	if err := os.WriteFile(hook, []byte(hookBody), 0o755); err != nil {
		t.Fatal(err)
	}
	return shim, repo, remote
}

func TestPushMissingMissionTrailerRefusedBeforeNetwork(t *testing.T) {
	real, err := os.ReadFile(repoRootFile(t, "scripts/git-hooks/pre-push"))
	if err != nil {
		t.Fatal(err)
	}
	shim, repo, _ := pushFixture(t, string(real))
	env := ownerEnv(shim, "")
	missions := filepath.Join(repo, ".commandem", "roadmap", "missions")
	if err := os.MkdirAll(missions, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(missions, "m-aaaaaaaa.toml"), []byte("id = \"m-aaaaaaaa\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, env, "add", "-A")
	if _, se, c := runGit(t, repo, env, "commit", "-q", "-m", "docs(roadmap): add mission"); c != 0 {
		t.Fatal(se)
	}
	// An unreachable remote proves "before network": a real push would fail
	// with a connection error, not with the Mission trailer message.
	runGit(t, repo, env, "remote", "set-url", "origin", filepath.Join(repo, "no-such-remote"))
	_, se, code := runGit(t, repo, env, "push", "origin", "main")
	if code == 0 {
		t.Fatalf("push passed: %s", se)
	}
	if !strings.Contains(se, "Mission trailers") || !strings.Contains(se, "m-aaaaaaaa") {
		t.Errorf("want the pre-push Mission trailer message, got: %s", se)
	}
	if strings.Contains(se, "does not appear to be a git repository") {
		t.Errorf("push reached the network: %s", se)
	}
	if !strings.Contains(se, "commandem: push result: origin main") || !strings.Contains(se, "exit=1") {
		t.Errorf("missing result line: %s", se)
	}
}

func TestPushSuccessPrintsResultLine(t *testing.T) {
	shim, repo, remote := pushFixture(t, "#!/bin/sh\n# COMMANDEM_TRAILERS_ONLY stub\nexit 0\n")
	env := ownerEnv(shim, "")
	_, se, code := runGit(t, repo, env, "push", "origin", "main")
	if code != 0 {
		t.Fatalf("push failed: %s", se)
	}
	head, _, _ := runGit(t, repo, env, "rev-parse", "--short=9", "HEAD")
	want := fmt.Sprintf("commandem: push result: origin main none..%s exit=0", strings.TrimSpace(head))
	lines := strings.Split(strings.TrimSpace(se), "\n")
	if got := lines[len(lines)-1]; got != want {
		t.Errorf("final line = %q, want %q", got, want)
	}
	if out, _, _ := runGit(t, repo, env, "-C", remote, "rev-parse", "--short=9", "main"); strings.TrimSpace(out) != strings.TrimSpace(head) {
		t.Errorf("remote did not receive the push")
	}
}
