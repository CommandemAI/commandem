package e2e

// Scoped pre-push tests (Mission m-8440db10, owner decision 2026-12-02): the
// push runs the tests a change can affect; the full suite runs nightly and in
// the background every N landings. Each check below was seen red first (the
// mutation is named beside it).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func scopeRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// copyScopeScripts copies the real scripts under test into a fixture repo.
func copyScopeScripts(t *testing.T, work string, rels ...string) {
	t.Helper()
	root := scopeRepoRoot(t)
	for _, rel := range rels {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(work, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// scopeModule writes a small module: a (leaf), b (imports a, its test needs
// A()==1), d (only an external test imports a), c (unrelated).
func scopeModule(t *testing.T, home, work string) {
	t.Helper()
	files := map[string]string{
		"go.mod":      "module example.com/scope\n\ngo 1.21\n",
		"a/a.go":      "package a\n\nfunc A() int { return 1 }\n",
		"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n",
		"b/b.go":      "package b\n\nimport \"example.com/scope/a\"\n\nfunc B() int { return a.A() }\n",
		"b/b_test.go": "package b\n\nimport \"testing\"\n\nfunc TestBNeedsOne(t *testing.T) {\n\tif B() != 1 {\n\t\tt.Fatal(\"dependent saw a changed A\")\n\t}\n}\n",
		"d/d.go":      "package d\n",
		"d/d_test.go": "package d_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/scope/a\"\n)\n\nfunc TestDXtestNeedsOne(t *testing.T) {\n\tif a.A() != 1 {\n\t\tt.Fatal(\"xtest importer saw a changed A\")\n\t}\n}\n",
		"c/c.go":      "package c\n",
		"c/c_test.go": "package c\n\nimport \"testing\"\n\nfunc TestC(t *testing.T) {}\n",
	}
	for rel, body := range files {
		writeFixtureFile(t, work, rel, body)
	}
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: module")
}

func scopeRev(t *testing.T, home, work, rev string) string {
	t.Helper()
	out, _, code := hookGit(t, home, work, nil, "rev-parse", rev)
	if code != 0 {
		t.Fatalf("rev-parse %s", rev)
	}
	return strings.TrimSpace(out)
}

// runScope runs push-scope.py; returns its single stdout line and the package list.
func runScope(t *testing.T, work, base, head string, env ...string) (string, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "scope")
	cmd := exec.Command("python3", filepath.Join(scopeRepoRoot(t), "scripts", "git-hooks", "push-scope.py"),
		"--repo", work, "--base", base, "--head", head, "--out", out)
	cmd.Env = append(os.Environ(), env...)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("push-scope: %v\n%s", err, raw)
	}
	pk, _ := os.ReadFile(out + ".packages")
	return strings.TrimSpace(string(raw)), string(pk)
}

func scopeTestEnv(t *testing.T) []string {
	t.Helper()
	// No commandem on PATH: the capped runner then calls go directly (no slot queue).
	bin := t.TempDir()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	if err := os.Symlink(goBin, filepath.Join(bin, "go")); err != nil {
		t.Fatal(err)
	}
	return []string{"PATH=" + bin + ":/usr/bin:/bin", "GOFLAGS=", "GOTOOLCHAIN=local",
		"GOCACHE=" + goEnvOf(t, "GOCACHE"), "GOMODCACHE=" + goEnvOf(t, "GOMODCACHE"), "GOPATH=" + goEnvOf(t, "GOPATH"),
		"HOME=" + t.TempDir()}
}

func goEnvOf(t *testing.T, key string) string {
	t.Helper()
	out, err := exec.Command("go", "env", key).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func runCapped(t *testing.T, work string, env []string, scopeFile string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(work, "scripts", "git-hooks", "go-test-capped.sh"), "--serial-split")
	cmd.Dir = work
	cmd.Env = append(append([]string{}, env...), "COMMANDEM_GO_TEST_SCOPE_FILE="+scopeFile, "COMMANDEM_GO_TEST_LOG_DIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

// (a) and (b): a planted failure in a DEPENDENT package fails the scoped run;
// a change to an unrelated package does not run that dependent at all.
// Mutations seen red: scope without reverse deps (a-case passed wrongly);
// scope = whole suite (b-case failed on the dependent).
func TestScopedPushRunsDependentsAndNothingElse(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "scope")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	copyScopeScripts(t, work, "scripts/go_package_jobs.py", "scripts/git-hooks/go-test-capped.sh", "scripts/git-hooks/go-test-events.py")
	scopeModule(t, home, work)
	c0 := scopeRev(t, home, work, "HEAD")
	env := scopeTestEnv(t)

	// Change the leaf so its dependents break: b's test and d's external test fail.
	commitFile(t, home, work, "a/a.go", "package a\n\nfunc A() int { return 2 }\n", "fix: change a")
	c1 := scopeRev(t, home, work, "HEAD")
	line, pk := runScope(t, work, c0, c1)
	if !strings.HasPrefix(line, "scoped:") {
		t.Fatalf("a leaf change must scope: %s", line)
	}
	if pk != "example.com/scope/a\nexample.com/scope/b\nexample.com/scope/d\n" {
		t.Fatalf("scope must be a plus its importers b and d (xtest-only importer included), not c:\n%s", pk)
	}
	scopeFile := filepath.Join(t.TempDir(), "s.packages")
	if err := os.WriteFile(scopeFile, []byte(pk), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := runCapped(t, work, env, scopeFile)
	if code == 0 || !strings.Contains(out, "TestBNeedsOne") || !strings.Contains(out, "TestDXtestNeedsOne") {
		t.Fatalf("a failing dependent must fail the scoped push, naming it (exit %d):\n%s", code, out)
	}

	// An unrelated change at the same (still broken) tree: only c is in scope,
	// so the broken dependents are not run, and the scoped run passes.
	commitFile(t, home, work, "c/c.go", "package c\n\n// touched\n", "chore: touch c")
	c2 := scopeRev(t, home, work, "HEAD")
	line, pk = runScope(t, work, c1, c2)
	if !strings.HasPrefix(line, "scoped:") || pk != "example.com/scope/c\n" {
		t.Fatalf("an unrelated change must scope to c alone (%s):\n%s", line, pk)
	}
	if err := os.WriteFile(scopeFile, []byte(pk), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = runCapped(t, work, env, scopeFile)
	if code != 0 || strings.Contains(out, "TestBNeedsOne") {
		t.Fatalf("scope must not run unrelated dependents (exit %d):\n%s", code, out)
	}
	// Control: the whole suite on this very tree IS red, so the scoped pass is a real selection.
	full := exec.Command("go", "test", "./...")
	full.Dir = work
	full.Env = append(os.Environ(), "GOFLAGS=")
	if raw, err := full.CombinedOutput(); err == nil {
		t.Fatalf("control: the full suite on the broken tree must fail:\n%s", raw)
	}
}

// (c) Paths that force the full suite, and the doubt cases. A plain change is
// the control that the answer can be "scoped".
func TestScopedPushForcesFullSuiteForReservedAndDoubtfulRanges(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "scope")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	scopeModule(t, home, work)
	base := scopeRev(t, home, work, "HEAD")

	forced := map[string]string{
		"internal/agents/x.go":            "package agents\n",
		"cmd/commandem/runner.go":         "package main\n",
		"cmd/commandem/agentq.go":         "package main\n",
		"cmd/commandem/autopilot.go":      "package main\n",
		"cmd/commandem/orchestrate.go":    "package main\n",
		"scripts/git-hooks/pre-push":      "#!/bin/sh\n",
		"internal/health/prepush_hook.sh": "#!/bin/sh\n",
		"internal/policy/p.go":            "package policy\n",
		".pre-commit-config.yaml":         "repos: []\n",
	}
	for rel, body := range forced {
		writeFixtureFile(t, work, rel, body)
		mustHookGit(t, home, work, "add", "-A")
		mustHookGit(t, home, work, "commit", "-q", "-m", "chore: touch "+rel)
		head := scopeRev(t, home, work, "HEAD")
		line, _ := runScope(t, work, base, head)
		if !strings.HasPrefix(line, "full:") {
			t.Errorf("%s must force the full suite, got %q", rel, line)
		}
		mustHookGit(t, home, work, "reset", "-q", "--hard", base)
	}
	// go.mod change.
	commitFile(t, home, work, "go.mod", "module example.com/scope\n\ngo 1.22\n", "chore: bump go")
	if line, _ := runScope(t, work, base, scopeRev(t, home, work, "HEAD")); !strings.HasPrefix(line, "full:") {
		t.Errorf("go.mod must force the full suite, got %q", line)
	}
	mustHookGit(t, home, work, "reset", "-q", "--hard", base)

	// Doubt: zero base, missing base, explicit switch.
	commitFile(t, home, work, "c/c.go", "package c\n\n// touched\n", "chore: touch c")
	head := scopeRev(t, home, work, "HEAD")
	if line, _ := runScope(t, work, strings.Repeat("0", 40), head); !strings.HasPrefix(line, "full:") {
		t.Errorf("zero base must be full, got %q", line)
	}
	if line, _ := runScope(t, work, strings.Repeat("1", 40), head); !strings.HasPrefix(line, "full:") {
		t.Errorf("unknown base must be full, got %q", line)
	}
	if line, _ := runScope(t, work, base, head, "COMMANDEM_FULL_SUITE=1"); !strings.HasPrefix(line, "full:") {
		t.Errorf("COMMANDEM_FULL_SUITE=1 must be full, got %q", line)
	}
	// Control: the same range, no doubt, is scoped.
	if line, pk := runScope(t, work, base, head); !strings.HasPrefix(line, "scoped:") || pk != "example.com/scope/c\n" {
		t.Errorf("control: an ordinary change must scope, got %q / %q", line, pk)
	}
	// Non-Go shells select nothing; a doc named by a test selects that test's package.
	writeFixtureFile(t, work, "menubar/App.swift", "// x\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: swift")
	if line, pk := runScope(t, work, base, scopeRev(t, home, work, "HEAD")); !strings.HasPrefix(line, "scoped: 1 of") || pk != "example.com/scope/c\n" {
		// base..head still holds the c change; menubar adds nothing.
		t.Errorf("menubar must add no package, got %q / %q", line, pk)
	}
}

// (d) End to end through the real pre-push hook: a scoped pass is recorded
// under its own suite name and never satisfies a full requirement (a push of
// the same tree to a new branch has no base, so it must run everything).
func TestScopedPassNeverSatisfiesAFullRequirement(t *testing.T) {
	home, work, env, seen := gatedRepo(t, "scopememo")
	copyScopeScripts(t, work, "scripts/git-hooks/push-scope.py")
	writeF(t, filepath.Join(work, "go.mod"), "module example.com/pp\n\ngo 1.21\n")
	writeFixtureFile(t, work, "p/p.go", "package p\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: module")
	// pre-commit stub that also reports the scope it was given.
	act := filepath.Join(home, "fake-act")
	writeF(t, act, "echo \"SCOPE=${COMMANDEM_GO_TEST_SCOPE_FILE:+set}\" >> "+seen+"\n")
	env = append(env, "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1")

	// First push touches the hooks themselves: a full run, recorded as go.
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push refused (%d): %s", code, errb)
	}
	// An ordinary change: scoped.
	commitFile(t, home, work, "p/p.go", "package p\n\n// change\n", "chore: change p")
	tree := treeOf(t, home, work, "HEAD")
	_, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main")
	if code != 0 {
		t.Fatalf("scoped push refused (%d): %s", code, errb)
	}
	if !strings.Contains(errb, "test scope: scoped:") {
		t.Fatalf("the push must announce its scope: %s", errb)
	}
	rawSeen, _ := os.ReadFile(seen)
	if !strings.HasSuffix(strings.TrimSpace(string(rawSeen)), "SCOPE=set") {
		t.Fatalf("the suite must receive the scope file:\n%s", rawSeen)
	}
	scopedMemo, _ := filepath.Glob(filepath.Join(work, ".git", "commandem-hook", "tested", "go-scoped-*."+tree))
	if len(scopedMemo) != 1 {
		t.Fatalf("a scoped pass must be recorded as go-scoped-<scope>, got %v", scopedMemo)
	}
	if got := recordedTrees(t, work); strings.Contains(strings.Join(got, " "), tree) {
		t.Fatalf("a scoped pass must NOT be recorded as a full pass: %v", got)
	}
	// Same tree, new branch: no base, so a full requirement. The scoped memo must not skip it.
	_, errb, code = hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/again")
	if code != 0 {
		t.Fatalf("full push refused (%d): %s", code, errb)
	}
	rawSeen, _ = os.ReadFile(seen)
	lines := strings.Split(strings.TrimSpace(string(rawSeen)), "\n")
	if got := lines[len(lines)-2]; !strings.HasPrefix(got, "SKIP= ") {
		t.Fatalf("the full requirement must run the suite despite a scoped memo, saw %q\n%s", got, rawSeen)
	}
	if lines[len(lines)-1] != "SCOPE=" {
		t.Fatalf("the full run must carry no scope: %q", lines[len(lines)-1])
	}
	// And now a full pass is on record, which does satisfy the same scoped push shape.
	if got := recordedTrees(t, work); !strings.Contains(strings.Join(got, " "), tree) {
		t.Fatalf("the full run must record a full pass: %v", got)
	}
}

// (e) The background full suite fires on the Nth landing, and files an owner
// step with the commit range, failing tests and log on a planted failure.
func TestBackgroundSuiteFiresOnNthLandingAndFilesOwnerStepOnFailure(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "repo")
	support := filepath.Join(home, "support")
	for _, d := range []string{work, support, filepath.Join(home, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	copyScopeScripts(t, work, "scripts/nightly-suite.sh", "scripts/git-hooks/background-suite.sh")
	pass := "test:\n\t@echo ok\n"
	fail := "test:\n\t@echo '--- FAIL: TestPlanted (0.00s)'; echo 'FAIL\texample.com/x'; exit 1\n"
	commitFile(t, home, work, "Makefile", pass, "chore: green base")
	flog := filepath.Join(home, "fake-commandem.log")
	writeF(t, filepath.Join(home, "bin", "commandem"), `#!/bin/sh
# fake commandem: slot run executes the command; roadmap --json lists two Missions;
# roadmap --set is recorded; everything else succeeds.
case "$1" in
slot) shift; while [ "$1" != -- ]; do shift; done; shift; exec "$@" ;;
roadmap)
  case " $* " in
  *" --json "*) echo '{"missions":[{"id":"m-other","status":"now"},{"id":"m-8440db10","status":"next"}]}' ;;
  *) echo "$*" >> "`+flog+`" ;;
  esac ;;
esac
exit 0
`)
	if err := os.Chmod(filepath.Join(home, "bin", "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + filepath.Join(home, "bin") + ":" + os.Getenv("PATH"), "COMMANDEM_SUPPORT_DIR=" + support,
		"COMMANDEM_BACKGROUND_SUITE_FOREGROUND=1", "COMMANDEM_BACKGROUND_SUITE_EVERY=3"}
	landed := func() (string, int) {
		cmd := exec.Command("bash", filepath.Join(work, "scripts", "git-hooks", "background-suite.sh"), "landed", work)
		cmd.Dir = work
		cmd.Env = append([]string{"HOME=" + home}, env...)
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return string(out), code
	}
	steps := func() string { raw, _ := os.ReadFile(flog); return string(raw) }

	// Plant the failure, then land twice: nothing runs. The third landing runs it.
	commitFile(t, home, work, "Makefile", fail, "fix: planted")
	for i := 1; i <= 2; i++ {
		out, _ := landed()
		if !strings.Contains(out, "landing counted") || steps() != "" {
			t.Fatalf("landing %d must only count:\n%s", i, out)
		}
	}
	out, code := landed()
	if code == 0 {
		t.Fatalf("the Nth landing must run the suite, and the planted failure must fail it:\n%s", out)
	}
	got := steps()
	for _, want := range []string{"--set 2", "--expect-id m-8440db10", "--task-state ask", "--step-kind task", "TestPlanted", "Log: ", "no earlier green run recorded"} {
		if !strings.Contains(got, want) {
			t.Fatalf("owner step missing %q:\n%s", want, got)
		}
	}
	if state, _ := os.ReadFile(filepath.Join(support, "prepush-full-suite.json")); !strings.Contains(string(state), `"result": "fail"`) || !strings.Contains(string(state), `"landings_since_full": 0`) {
		t.Fatalf("state file must record the failed run and reset the counter:\n%s", state)
	}

	// Fix it; three more landings give a green run and a recorded last-green.
	commitFile(t, home, work, "Makefile", pass, "fix: green")
	green := scopeRev(t, home, work, "HEAD")
	for i := 0; i < 2; i++ {
		landed()
	}
	before := steps()
	if out, code := landed(); code != 0 {
		t.Fatalf("a green tree must pass the background run (exit %d):\n%s", code, out)
	}
	if steps() != before {
		t.Fatalf("a green run must file no owner step:\n%s", steps())
	}
	if state, _ := os.ReadFile(filepath.Join(support, "prepush-full-suite.json")); !strings.Contains(string(state), `"sha": "`+green+`"`) {
		t.Fatalf("last_green must name %s:\n%s", green, state)
	}

	// Break it again: the next failure reports the commits since the last green.
	commitFile(t, home, work, "Makefile", fail, "fix: broken again")
	for i := 0; i < 2; i++ {
		landed()
	}
	landed()
	if !strings.Contains(steps(), "1 commits since last green: "+green[:9]) {
		t.Fatalf("the owner step must give the range since the last green:\n%s", steps())
	}
}
