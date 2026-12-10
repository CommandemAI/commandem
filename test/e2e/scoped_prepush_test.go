package e2e

// Scoped pre-push tests (Mission m-8440db10, owner decision 2026-12-02): the
// push runs the tests a change can affect; the full suite runs nightly and in
// the background every N landings. Each check below was seen red first (the
// mutation is named beside it).

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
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
		"go.mod":                     "module example.com/scope\n\ngo 1.21\n",
		"a/a.go":                     "package a\n\nfunc A() int { return 1 }\n",
		"a/a_test.go":                "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n",
		"b/b.go":                     "package b\n\nimport \"example.com/scope/a\"\n\nfunc B() int { return a.A() }\n",
		"b/b_test.go":                "package b\n\nimport \"testing\"\n\nfunc TestBNeedsOne(t *testing.T) {\n\tif B() != 1 {\n\t\tt.Fatal(\"dependent saw a changed A\")\n\t}\n}\n",
		"d/d.go":                     "package d\n",
		"d/d_test.go":                "package d_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/scope/a\"\n)\n\nfunc TestDXtestNeedsOne(t *testing.T) {\n\tif a.A() != 1 {\n\t\tt.Fatal(\"xtest importer saw a changed A\")\n\t}\n}\n",
		"c/c.go":                     "package c\n",
		"c/c_test.go":                "package c\n\nimport \"testing\"\n\nfunc TestC(t *testing.T) {\n\t_ = \"x.md\" // names a doc: must not pull c in for a docs-only push\n}\n",
		"cmd/commandem/main.go":      "package main\n\nimport \"example.com/scope/a\"\n\nfunc main() { _ = a.A() }\n",
		"cmd/commandem/main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestGoldenOutputs(t *testing.T) {}\n",
		"test/e2e/e2e.go":            "package e2e\n",
		"test/e2e/e2e_test.go":       "package e2e\n\nimport (\n\t\"testing\"\n\n\t\"example.com/scope/a\"\n)\n\nfunc TestSiteReferenceCLIContract(t *testing.T) { _ = a.A() }\n",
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

func runScope(t *testing.T, work, base, head string, env ...string) (string, string) {
	t.Helper()
	line, pk, _, _ := runScopeAt(t, work, base, head, env...)
	return line, pk
}

// runScopeAt runs push-scope.py; returns its single stdout line, the package
// list, the fast-check list and the output prefix.
func runScopeAt(t *testing.T, work, base, head string, env ...string) (string, string, string, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "scope")
	cmd := exec.Command("python3", filepath.Join(scopeRepoRoot(t), "scripts", "git-hooks", "push-scope.py"),
		"--repo", work, "--base", base, "--head", head, "--out", out)
	// Fixture modules do not contain the real always-run packages; unless a test
	// sets its own list, none is required (an empty list means no always-run set).
	// The importer-closure tests pin the WIDE scope; narrow-default tests pass
	// "COMMANDEM_PUSH_WIDE=" (later env entries win).
	cmd.Env = append(append(os.Environ(), "COMMANDEM_PUSH_SCOPE_ALWAYS=", "COMMANDEM_PUSH_WIDE=1"), env...)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("push-scope: %v\n%s", err, raw)
	}
	pk, _ := os.ReadFile(out + ".packages")
	ck, _ := os.ReadFile(out + ".checks")
	return strings.TrimSpace(string(raw)), string(pk), string(ck), out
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

func TestScopedPushReservedIncludesImportersAndE2E(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "reserved", "")
	scopeModule(t, home, work)
	copyScopeScripts(t, work, "scripts/go_package_jobs.py", "scripts/git-hooks/go-test-capped.sh", "scripts/git-hooks/go-test-events.py")
	writeFixtureFile(t, work, "internal/agents/agent.go", "package agents\nconst Value = 1\n")
	writeFixtureFile(t, work, "importer/use.go", `package importer
import "example.com/scope/internal/agents"
var Value = agents.Value
`)
	writeFixtureFile(t, work, "importer/use_test.go", `package importer
import "testing"
func TestImporterContract(t *testing.T) {
	if Value != 1 { t.Fatalf("importer contract broken: got %d", Value) }
}
`)
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-qm", "chore: seed reserved scope")
	base := scopeRev(t, home, work, "HEAD")
	commitFile(t, home, work, "internal/agents/agent.go", "package agents\nconst Value = 2\n", "chore: change agent")
	line, packages, _, prefix := runScopeAt(t, work, base, scopeRev(t, home, work, "HEAD"))
	want := "example.com/scope/importer\nexample.com/scope/internal/agents\nexample.com/scope/test/e2e\n"
	if !strings.HasPrefix(line, "scoped:") || packages != want {
		t.Fatalf("reserved change needs its importers and e2e, got %q / %q", line, packages)
	}
	out, code := runCapped(t, work, scopeTestEnv(t), prefix+".packages")
	if code == 0 || !strings.Contains(out, "importer contract broken") {
		t.Fatalf("scoped suite must catch the importer break (exit %d): %s", code, out)
	}

	// Narrow default (no COMMANDEM_PUSH_WIDE): a reserved change still pulls
	// in the e2e package (audit 2026-12-06 finding 6b), though not importers.
	line, packages, _, _ = runScopeAt(t, work, base, scopeRev(t, home, work, "HEAD"), "COMMANDEM_PUSH_WIDE=")
	if want := "example.com/scope/internal/agents\nexample.com/scope/test/e2e\n"; !strings.HasPrefix(line, "scoped:") || packages != want {
		t.Fatalf("narrow reserved change needs e2e, got %q / %q", line, packages)
	}
}

func TestScopedPushForcesFullSuiteForRiskyAndDoubtfulRanges(t *testing.T) {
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
	env = append(env, "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1", "COMMANDEM_PUSH_SCOPE_ALWAYS=")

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

// (e) The background full suite run files an owner
// step with the commit range, failing tests and log on a planted failure.
func TestBackgroundSuiteFiresOnNthLandingAndRecordsFailureWithoutOwnerStep(t *testing.T) {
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
		"COMMANDEM_BACKGROUND_SUITE_EVERY=3"}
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
	// The Nth landing only defers (see test f); the run itself is the `run` verb
	// the nightly shares, so these cases drive it directly on the main commit.
	runNow := func() (string, int) {
		cmd := exec.Command("bash", filepath.Join(work, "scripts", "git-hooks", "background-suite.sh"), "run", "refs/heads/main", work)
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
	landed()
	out, code := runNow()
	if code == 0 {
		t.Fatalf("the run must fail on the planted failure, and the planted failure must fail it:\n%s", out)
	}
	// A failed suite is a health signal (the recorded fail below), never an
	// owner step: no roadmap call at all. The cause stays on stderr and in the log.
	if got := steps(); got != "" {
		t.Fatalf("a failed suite must file no owner step, roadmap calls:\n%s", got)
	}
	for _, want := range []string{"TestPlanted", "Log: ", "no earlier green run recorded"} {
		if !strings.Contains(out, want) {
			t.Fatalf("failure summary missing %q:\n%s", want, out)
		}
	}
	if state, _ := os.ReadFile(filepath.Join(support, "prepush-full-suite.json")); !strings.Contains(string(state), `"result": "fail"`) || !strings.Contains(string(state), `"landings_since_full": 0`) {
		t.Fatalf("state file must record the failed run and reset the counter:\n%s", state)
	}

	// Fix it; three more landings give a green run and a recorded last-green.
	commitFile(t, home, work, "Makefile", pass, "fix: green")
	green := scopeRev(t, home, work, "HEAD")
	before := steps()
	if out, code := runNow(); code != 0 {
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
	again, _ := runNow()
	if !strings.Contains(again, "1 commits since last green: "+green[:9]) {
		t.Fatalf("the failure summary must give the range since the last green:\n%s", again)
	}
	if steps() != "" {
		t.Fatalf("a repeated failure must still file no owner step:\n%s", steps())
	}
}

func scopeFixture(t *testing.T) (home, work string) {
	t.Helper()
	home = t.TempDir()
	work = filepath.Join(home, "scope")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	copyScopeScripts(t, work, "scripts/go_package_jobs.py", "scripts/git-hooks/go-test-capped.sh", "scripts/git-hooks/go-test-events.py")
	scopeModule(t, home, work)
	return
}

func scopeCommit(t *testing.T, home, work, rel, body string) (string, string) {
	t.Helper()
	base := scopeRev(t, home, work, "HEAD")
	writeFixtureFile(t, work, rel, body)
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: touch "+rel)
	return base, scopeRev(t, home, work, "HEAD")
}

// Owner decision 2026-12-02: cmd/commandem and test/e2e (the slowest packages,
// importing nearly everything) run in a scoped push only when a file inside
// them changed; otherwise the background and nightly suites cover them.
// (1) a leaf change runs neither; (2) a change inside cmd/commandem runs both;
// a change inside test/e2e alone runs only it.
func TestScopedPushSkipsCmdAndE2EUnlessTheyChanged(t *testing.T) {
	home, work := scopeFixture(t)
	const cmd, e2e = "example.com/scope/cmd/commandem\n", "example.com/scope/test/e2e\n"

	base, head := scopeCommit(t, home, work, "a/a.go", "package a\n\nfunc A() int { return 1 }\n// leaf\n")
	line, pk := runScope(t, work, base, head)
	if !strings.HasPrefix(line, "scoped:") || strings.Contains(pk, "cmd/commandem") || strings.Contains(pk, "test/e2e") {
		t.Fatalf("(1) a leaf change must not run cmd/commandem or test/e2e (both import it):\n%s\n%s", line, pk)
	}
	if !strings.Contains(pk, "scope/b\n") {
		t.Fatalf("(1) control: ordinary dependents still run:\n%s", pk)
	}

	base, head = scopeCommit(t, home, work, "cmd/commandem/main.go", "package main\n\nimport \"example.com/scope/a\"\n\nfunc main() { _ = a.A() }\n// cmd\n")
	_, pk = runScope(t, work, base, head)
	if !strings.Contains(pk, cmd) || !strings.Contains(pk, e2e) {
		t.Fatalf("(2) a change inside cmd/commandem must run cmd/commandem AND test/e2e:\n%s", pk)
	}
	base, head = scopeCommit(t, home, work, "cmd/commandem/testdata/golden/x.golden", "g\n")
	_, pk = runScope(t, work, base, head)
	if !strings.Contains(pk, cmd) || !strings.Contains(pk, e2e) {
		t.Fatalf("(2) a golden under cmd/commandem must run both:\n%s", pk)
	}

	base, head = scopeCommit(t, home, work, "test/e2e/e2e.go", "package e2e\n\n// only\n")
	_, pk = runScope(t, work, base, head)
	if pk != e2e {
		t.Fatalf("a test/e2e-only change runs only test/e2e:\n%s", pk)
	}
}

// (3) A docs-only change runs zero Go test packages (c's test names x.md and
// must not be pulled in) but still runs the fast checks: go build, docs
// freshness, and for reference/verb-index pages the CLI contract tests.
func TestScopedDocsOnlyPushRunsNoGoTestsButStillRunsFastChecks(t *testing.T) {
	home, work := scopeFixture(t)
	marker := filepath.Join(home, "freshness-ran")
	writeFixtureFile(t, work, "scripts/verify_docs_freshness.py", "import pathlib\npathlib.Path(r'"+marker+"').write_text('ran')\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: freshness stub")
	env := scopeTestEnv(t)

	base, head := scopeCommit(t, home, work, "docs/x.md", "# changed\n")
	line, pk, checks, prefix := runScopeAt(t, work, base, head)
	if !strings.HasPrefix(line, "scoped: 0 of") || pk != "" || checks != "docs-freshness\n" {
		t.Fatalf("docs-only must select no packages and the freshness check: %q / %q / %q", line, pk, checks)
	}
	out, code := runCapped(t, work, env, prefix+".packages")
	if code != 0 || !strings.Contains(out, "SCOPED run: 0+0") || strings.Contains(out, "step parallel") {
		t.Fatalf("no Go test step may run for docs-only (exit %d):\n%s", code, out)
	}
	if _, err := os.Stat(marker); err != nil || !strings.Contains(out, "fast check docs-freshness") {
		t.Fatalf("the docs freshness check must still run:\n%s", out)
	}

	// A reference page also runs the CLI contract checks, outside the scope.
	base, head = scopeCommit(t, home, work, "gallery/reference-cli.json", "{}\n")
	line, pk, checks, prefix = runScopeAt(t, work, base, head)
	if pk != "" || checks != "docs-freshness\ncli-contract\n" {
		t.Fatalf("a reference page selects the CLI contract checks, no packages: %q / %q / %q", line, pk, checks)
	}
	out, code = runCapped(t, work, env, prefix+".packages")
	if code != 0 || !strings.Contains(out, "fast check cli-goldens") || !strings.Contains(out, "fast check site-pin") {
		t.Fatalf("CLI contract checks must run (exit %d):\n%s", code, out)
	}
	// Control: a failing check fails the push even with zero packages.
	writeFixtureFile(t, work, "scripts/verify_docs_freshness.py", "import sys\nsys.exit(3)\n")
	if out, code := runCapped(t, work, env, prefix+".packages"); code == 0 {
		t.Fatalf("a red freshness check must fail a docs-only push by default:\n%s", out)
	}
	out, code = runCapped(t, work, append(env, "COMMANDEM_DOCS_FRESHNESS_ADVISORY=1"), prefix+".packages")
	if code != 0 || !strings.Contains(out, "WARNING docs-freshness is red") {
		t.Fatalf("the advisory escape must pass and say so (exit %d):\n%s", code, out)
	}
}

// (f) Deferral (Mission m-a7a462a7; draft by Codex reviewed and merged). Trigger:
// the every-3-landings full run started in the daytime and loaded the machine.
// The Nth landing, at any hour, must NOT start the suite: it records a pending
// marker and an append-only log line naming the nightly time read from the
// launchd plist. The nightly run (here: its `record` call on a descendant
// commit) clears the marker; a run on an older commit does not.
func TestBackgroundSuiteDefersNthLandingToNightly(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "repo")
	support := filepath.Join(home, "support")
	for _, d := range []string{work, support} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	copyScopeScripts(t, work, "scripts/nightly-suite.sh", "scripts/git-hooks/background-suite.sh",
		"scripts/launchd/com.scarcrux.commandem.nightly-suite.plist")
	ran := filepath.Join(home, "suite-ran")
	commitFile(t, home, work, "Makefile", "test:\n\t@echo ran >> "+ran+"\n", "chore: base")
	first := scopeRev(t, home, work, "HEAD")
	script := filepath.Join(work, "scripts", "git-hooks", "background-suite.sh")
	sh := func(args ...string) string {
		cmd := exec.Command("bash", append([]string{script}, args...)...)
		cmd.Dir = work
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_SUPPORT_DIR=" + support,
			"COMMANDEM_BACKGROUND_SUITE_EVERY=3"}
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	stateOf := func() string {
		b, _ := os.ReadFile(filepath.Join(support, "prepush-full-suite.json"))
		return string(b)
	}
	for i := 1; i <= 3; i++ {
		out := sh("landed", work)
		if _, err := os.Stat(ran); err == nil {
			t.Fatalf("landing %d started the suite:\n%s", i, out)
		}
	}
	if !strings.Contains(stateOf(), `"pending"`) {
		t.Fatalf("the Nth landing must leave a pending marker:\n%s", stateOf())
	}
	logb, _ := os.ReadFile(filepath.Join(support, "background-suite", "decisions.log"))
	if !strings.Contains(string(logb), " defer ") || !strings.Contains(string(logb), "03:00") {
		t.Fatalf("the deferral must be logged with its reason and the nightly time from the plist:\n%s", logb)
	}
	// A run on a commit that does not contain the pending commit leaves it pending.
	commitFile(t, home, work, "Makefile", "test:\n\t@echo ran >> "+ran+"\n# more\n", "chore: later")
	later := scopeRev(t, home, work, "HEAD")
	for i := 0; i < 3; i++ {
		sh("landed", work)
	}
	sh("record", first, "pass", "log", "nightly")
	if !strings.Contains(stateOf(), `"pending"`) {
		t.Fatalf("a run on an older commit must not clear the marker:\n%s", stateOf())
	}
	sh("record", later, "pass", "log", "nightly")
	if strings.Contains(stateOf(), `"pending"`) {
		t.Fatalf("a run on a descendant commit must clear the marker:\n%s", stateOf())
	}
}

// (g) Repo-scanning tests always run (Mission m-e0a9666c "no false greens").
// Trigger: a menubar-only push selected no Go package, but spellguard, rules,
// privacygate, designtokens, agents and friends walk or read the repo root
// (menubar/ios/web included), so a Swift change could break them and the push
// would not know. The list was verified by grep for repo-root walks, "../.."
// reads and runtime.Caller-based path lookups.

// alwaysRunList parses ALWAYS_RUN out of push-scope.py, so the tests follow the
// script instead of keeping a second copy of the list.
func alwaysRunList(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(scopeRepoRoot(t), "scripts", "git-hooks", "push-scope.py"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)ALWAYS_RUN = \((.*?)\)`).FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatal("ALWAYS_RUN not found in push-scope.py")
	}
	var names []string
	for _, q := range regexp.MustCompile(`"([a-z]+)"`).FindAllStringSubmatch(m[1], -1) {
		names = append(names, q[1])
	}
	if len(names) == 0 {
		t.Fatal("ALWAYS_RUN is empty")
	}
	return names
}

func TestAlwaysRunListNamesRealPackagesAndTheKnownScanners(t *testing.T) {
	names := alwaysRunList(t)
	for _, want := range []string{"spellguard", "contract", "privacygate", "rules", "agentcapabilities", "experiment", "buildslot", "designtokens", "agents", "pushrelay", "providerparity"} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("ALWAYS_RUN must include %s (its tests read the repo root); have %v", want, names)
		}
	}
	// Every listed package must exist in the real repo and have tests, or the
	// list is silently shrinking (a rename or delete).
	for _, n := range names {
		dir := filepath.Join(scopeRepoRoot(t), "internal", n)
		tests, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
		if len(tests) == 0 {
			t.Errorf("ALWAYS_RUN names internal/%s, which does not exist or has no tests", n)
		}
	}
}

func scanFixture(t *testing.T, names []string) (home, work, base string) {
	t.Helper()
	home, work = scopeFixture(t)
	for _, name := range names {
		writeFixtureFile(t, work, "internal/"+name+"/x.go", "package "+name+"\n")
		writeFixtureFile(t, work, "internal/"+name+"/x_test.go", "package "+name+"\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n")
	}
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: scanners")
	base = scopeRev(t, home, work, "HEAD")
	writeFixtureFile(t, work, "menubar/App.swift", "// swift only\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: swift only")
	return
}

func TestScopedPushAlwaysRunsRepoScanningPackages(t *testing.T) {
	always := alwaysRunList(t)
	home, work, base := scanFixture(t, always)
	// The default list (no override) is what the hook uses.
	line, pk, _, _ := runScopeAt(t, work, base, scopeRev(t, home, work, "HEAD"), "COMMANDEM_PUSH_SCOPE_ALWAYS="+strings.Join(always, ","))
	if !strings.HasPrefix(line, "scoped:") {
		t.Fatalf("a menubar-only diff is a scoped push, got %q", line)
	}
	for _, name := range always {
		if !strings.Contains(pk, "example.com/scope/internal/"+name+"\n") {
			t.Errorf("a menubar-only diff must still select %s:\n%s", name, pk)
		}
	}
	for _, other := range []string{"scope/a\n", "scope/b\n", "scope/c\n", "scope/d\n", "cmd/commandem", "test/e2e"} {
		if strings.Contains(pk, other) {
			t.Errorf("only the repo-scanning packages are always on, got %s in:\n%s", other, pk)
		}
	}
}

// A renamed or deleted always-run package must not shrink the list silently:
// the scope falls back to the full suite and names the missing package.
func TestScopedPushFallsBackToFullWhenAnAlwaysRunPackageIsMissing(t *testing.T) {
	always := alwaysRunList(t)
	home, work, base := scanFixture(t, always[1:]) // the first listed package is absent
	line, _, _, _ := runScopeAt(t, work, base, scopeRev(t, home, work, "HEAD"), "COMMANDEM_PUSH_SCOPE_ALWAYS="+strings.Join(always, ","))
	if !strings.HasPrefix(line, "full:") || !strings.Contains(line, always[0]) {
		t.Fatalf("a missing always-run package must force a full run naming it (%s), got %q", always[0], line)
	}
	// Control: with every listed package present the same diff is scoped.
	home, work, base = scanFixture(t, always)
	if line, _, _, _ := runScopeAt(t, work, base, scopeRev(t, home, work, "HEAD"), "COMMANDEM_PUSH_SCOPE_ALWAYS="+strings.Join(always, ",")); !strings.HasPrefix(line, "scoped:") {
		t.Fatalf("control: all present must stay scoped, got %q", line)
	}
}

// Owner decision 2026-12-06: by default a push tests only the changed
// packages (no importer closure, no e2e for a reserved or cmd change); the
// nightly full suite is the backstop. Seen red before the change: the default
// scope was a plus importers b and d.
func TestScopedPushDefaultIsChangedPackagesOnly(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "scope")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	scopeModule(t, home, work)
	c0 := scopeRev(t, home, work, "HEAD")
	commitFile(t, home, work, "a/a.go", "package a\n\nfunc A() int { return 2 }\n", "fix: change a")
	c1 := scopeRev(t, home, work, "HEAD")
	line, pk, _, _ := runScopeAt(t, work, c0, c1, "COMMANDEM_PUSH_WIDE=")
	if !strings.HasPrefix(line, "scoped:") || pk != "example.com/scope/a\n" {
		t.Fatalf("default scope must be the changed package alone (%s):\n%s", line, pk)
	}
	// Control: the wide mode on the same range still adds the importers.
	_, wide, _, _ := runScopeAt(t, work, c0, c1)
	if wide == pk {
		t.Fatalf("control: wide scope must differ from the narrow default:\n%s", wide)
	}
}

// A Go-only change must not pull the repo-wide lint packages (internal/rules
// and internal/privacygate) into the push. They run when that package changed
// or it directly imports a changed package. Other repo scanners stay on.
// Seen red before the filter: a one-file change of package a selected rules
// and privacygate from the always-run set.
func TestGoOnlyPushDoesNotAlwaysRunRepoWideLintPackages(t *testing.T) {
	names := []string{"rules", "privacygate", "spellguard"}
	home, work, _ := scanFixture(t, names)
	env := []string{"COMMANDEM_PUSH_WIDE=", "COMMANDEM_PUSH_SCOPE_ALWAYS=" + strings.Join(names, ",")}
	parent := scopeRev(t, home, work, "HEAD")
	commitFile(t, home, work, "a/a.go", "package a\n\nfunc A() int { return 2 }\n", "fix: change a")
	line, pk, _, _ := runScopeAt(t, work, parent, scopeRev(t, home, work, "HEAD"), env...)
	if !strings.HasPrefix(line, "scoped:") {
		t.Fatalf("a one-file Go change must stay scoped, got %q", line)
	}
	for _, want := range []string{"example.com/scope/a\n", "example.com/scope/internal/spellguard\n"} {
		if !strings.Contains(pk, want) {
			t.Errorf("scope must include %s:\n%s", want, pk)
		}
	}
	for _, skip := range []string{
		"example.com/scope/internal/rules\n",
		"example.com/scope/internal/privacygate\n",
		"example.com/scope/b\n",
		"example.com/scope/cmd/commandem\n",
	} {
		if strings.Contains(pk, skip) {
			t.Errorf("a one-file Go change must not select %s:\n%s", skip, pk)
		}
	}

	writeFixtureFile(t, work, "internal/privacygate/x.go", "package privacygate\n\nimport \"example.com/scope/a\"\n\nfunc Use() int { return a.A() }\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: privacygate imports a")
	mid := scopeRev(t, home, work, "HEAD")
	commitFile(t, home, work, "a/a.go", "package a\n\nfunc A() int { return 3 }\n", "fix: change a again")
	line, pk, _, _ = runScopeAt(t, work, mid, scopeRev(t, home, work, "HEAD"), env...)
	if !strings.HasPrefix(line, "scoped:") || !strings.Contains(pk, "example.com/scope/internal/privacygate\n") {
		t.Fatalf("a lint package that imports the changed package must stay in scope (%s):\n%s", line, pk)
	}
	if strings.Contains(pk, "example.com/scope/internal/rules\n") {
		t.Fatalf("rules does not import the change and must stay out:\n%s", pk)
	}
}

func TestBackgroundSuiteFreshnessNeedsAnActualGreen(t *testing.T) {
	script := filepath.Join(scopeRepoRoot(t), "scripts", "git-hooks", "background-suite.sh")
	now := time.Now().UTC()
	for _, tc := range []struct {
		name  string
		state string
		pass  bool
	}{
		{"missing green", `{"schema":1}`, false},
		{"unreadable timestamp", `{"schema":1,"last_green":{"at":"invalid"}}`, false},
		{"stale green", fmt.Sprintf(`{"schema":1,"last_green":{"at":%q}}`, now.Add(-72*time.Hour).Format(time.RFC3339)), false},
		{"fresh green", fmt.Sprintf(`{"schema":1,"last_green":{"at":%q}}`, now.Format(time.RFC3339)), true},
		{"killed runner", fmt.Sprintf(`{"schema":1,"last_green":{"at":%q},"running":{"sha":"candidate","pid":2147483647}}`, now.Format(time.RFC3339)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeF(t, filepath.Join(dir, "prepush-full-suite.json"), tc.state)
			cmd := exec.Command("bash", script, "freshness")
			cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "COMMANDEM_SUPPORT_DIR=" + dir}
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.pass {
				t.Fatalf("freshness success = %t, want %t: %s", err == nil, tc.pass, out)
			}
		})
	}
}

func TestBackgroundSuiteInconclusiveRetainsPendingRerun(t *testing.T) {
	dir := t.TempDir()
	mustHookGit(t, dir, dir, "init", "-q", "-b", "main")
	mustHookGit(t, dir, dir, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, dir, dir, "config", "user.name", "Fixture")
	commitFile(t, dir, dir, "fixture", "fixture", "chore: fixture")
	sha := scopeRev(t, dir, dir, "HEAD")
	ledger := filepath.Join(dir, "prepush-full-suite.json")
	writeF(t, ledger, fmt.Sprintf(`{"schema":1,"landings_since_full":3,"pending":{"sha":%q}}`, sha))
	script := filepath.Join(scopeRepoRoot(t), "scripts", "git-hooks", "background-suite.sh")
	run := func(args ...string) ([]byte, error) {
		t.Helper()
		cmd := exec.Command("bash", append([]string{script}, args...)...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "COMMANDEM_SUPPORT_DIR=" + dir}
		return cmd.CombinedOutput()
	}
	if out, err := run("record", sha, "inconclusive", "fixture.log"); err != nil {
		t.Fatalf("record inconclusive: %v: %s", err, out)
	}
	state, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(state), `"pending"`) ||
		!strings.Contains(string(state), `"landings_since_full": 3`) ||
		strings.Contains(string(state), `"last_green"`) {
		t.Fatalf("an interrupted run lost its rerun or became green: %s", state)
	}
	if out, err := run("freshness"); err == nil {
		t.Fatalf("freshness accepted an interrupted run: %s", out)
	}
	if out, err := run("record", sha, "pass", "fixture.log"); err != nil {
		t.Fatalf("record successful rerun: %v: %s", err, out)
	}
	if out, err := run("freshness"); err != nil {
		t.Fatalf("freshness refused the successful rerun: %v: %s", err, out)
	}
}
