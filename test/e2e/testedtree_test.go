package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testedTreeScript(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "scripts", "git-hooks", "tested-tree.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// tt runs tested-tree.sh in dir and returns (stdout+stderr, exit code).
func tt(t *testing.T, home, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{testedTreeScript(t)}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v", err)
	}
	return string(out), code
}

// Recorded tree skips; a one-byte change does not; any doubt (dirty tree,
// different toolchain, forced run, missing record, another suite) runs.
func TestTestedTreeSkipsOnlyTheExactRecordedCleanTree(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "treeproj", "")
	tc := []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=go-test-toolchain-1"}

	if out, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatalf("no record yet but check said skip: %s", out)
	}
	if out, code := tt(t, home, work, tc, "record", "go"); code != 0 {
		t.Fatalf("record on a clean tree failed (%d): %s", code, out)
	}

	out, code := tt(t, home, work, tc, "check", "go")
	if code != 0 || !strings.Contains(out, "recorded pass") {
		t.Fatalf("recorded clean tree must skip and say why (code %d): %s", code, out)
	}

	// Different suite name: no record.
	if _, code := tt(t, home, work, tc, "check", "swift-full"); code == 0 {
		t.Fatal("a go pass must not satisfy the swift-full suite")
	}
	// Forced run.
	if _, code := tt(t, home, work, append([]string{"COMMANDEM_FORCE_TESTS=1"}, tc...), "check", "go"); code == 0 {
		t.Fatal("COMMANDEM_FORCE_TESTS=1 must force the run")
	}
	// Different toolchain.
	if _, code := tt(t, home, work, []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=go-test-toolchain-2"}, "check", "go"); code == 0 {
		t.Fatal("a different toolchain must not reuse the record")
	}
	// Dirty working tree (tracked edit, then untracked file).
	writeF(t, filepath.Join(work, "main.go"), "package main\nfunc main() {}\n// x\n")
	if out, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatalf("a dirty tree must run the tests: %s", out)
	}
	if out, code := tt(t, home, work, tc, "record", "go"); code == 0 {
		t.Fatalf("recording must refuse a dirty tree: %s", out)
	}
	mustHookGit(t, home, work, "checkout", "--", "main.go")
	writeF(t, filepath.Join(work, "new_test.go"), "package main\n")
	if _, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatal("an untracked file must count as dirty")
	}
	if err := os.Remove(filepath.Join(work, "new_test.go")); err != nil {
		t.Fatal(err)
	}
	if _, code := tt(t, home, work, tc, "check", "go"); code != 0 {
		t.Fatal("clean again: the record must apply again")
	}

	// A ONE-BYTE change, committed, is a different tree: no skip.
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//\n", "chore: one byte")
	if out, code := tt(t, home, work, tc, "check", "go"); code == 0 {
		t.Fatalf("a changed tree reused an old record: %s", out)
	}
}

// pre-push must skip ONLY go-test-all, only for a recorded clean tree, and
// must record a pass after the tests really ran.
func TestPrePushSkipsGoTestsForRecordedTreeAndRecordsAfterARun(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "skipproj", "")

	// The hook finds the helper in the pushing worktree's scripts/git-hooks.
	hooks := filepath.Join(work, "scripts", "git-hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(testedTreeScript(t))
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(hooks, "tested-tree.sh"), string(src))
	writeF(t, filepath.Join(work, ".pre-commit-config.yaml"),
		"repos:\n  - repo: local\n    hooks:\n      - id: go-test-all\n        name: go test\n        entry: true\n        language: system\n        stages: [pre-push]\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: hooks")

	// A fake pre-commit that records the SKIP it was given.
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(home, "skip-seen")
	writeF(t, filepath.Join(bin, "pre-commit"), "#!/bin/sh\necho \"SKIP=${SKIP:-}\" >> "+seen+"\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1"}
	lastSkip := func() string {
		raw, _ := os.ReadFile(seen)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		return lines[len(lines)-1]
	}

	// First push: no record, so the tests run (no SKIP) and a pass is recorded.
	if out, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push refused (%d)\n%s\n%s", code, out, errb)
	}
	if got := lastSkip(); got != "SKIP=" {
		t.Fatalf("first push must run go-test-all, saw %q", got)
	}

	// Second push of the same tree (a new branch name): skipped, and said why.
	_, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/again")
	if code != 0 {
		t.Fatalf("second push refused (%d): %s", code, errb)
	}
	if got := lastSkip(); got != "SKIP=go-test-all" {
		t.Fatalf("recorded tree must skip go-test-all, saw %q", got)
	}
	if !strings.Contains(errb, "skipping go test") {
		t.Fatalf("the skip must be announced on stderr: %s", errb)
	}

	// One-byte change: runs again.
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//\n", "chore: one byte")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push refused (%d): %s", code, errb)
	}
	if got := lastSkip(); got != "SKIP=" {
		t.Fatalf("a changed tree must run go-test-all, saw %q", got)
	}

	// Forced run on a recorded tree.
	if _, errb, code := hookGit(t, home, work, append([]string{"COMMANDEM_FORCE_TESTS=1"}, env...), "push", "-q", "origin", "main:refs/heads/forced"); code != 0 {
		t.Fatalf("forced push refused (%d): %s", code, errb)
	}
	if got := lastSkip(); got != "SKIP=" {
		t.Fatalf("COMMANDEM_FORCE_TESTS=1 must run go-test-all, saw %q", got)
	}
}

// gatedRepo is a hook repo wired for the exported-tree gate: the tracked
// tested-tree helper, a go-test-all pre-push config, and a fake pre-commit
// whose behavior a test scripts through the file <home>/fake-act (a shell
// snippet run INSIDE the fake, i.e. mid-suite). The fake logs "SKIP=<v> PWD=<dir>".
func gatedRepo(t *testing.T, name string) (home, work string, env []string, seen string) {
	t.Helper()
	home = t.TempDir()
	work = newHookRepo(t, home, name, "")
	hooks := filepath.Join(work, "scripts", "git-hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(testedTreeScript(t))
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(hooks, "tested-tree.sh"), string(src))
	writeF(t, filepath.Join(work, ".pre-commit-config.yaml"),
		"repos:\n  - repo: local\n    hooks:\n      - id: go-test-all\n        name: go test\n        entry: true\n        language: system\n        stages: [pre-push]\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: hooks")
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	seen = filepath.Join(home, "skip-seen")
	act := filepath.Join(home, "fake-act")
	writeF(t, act, "")
	writeF(t, filepath.Join(bin, "pre-commit"),
		"#!/bin/sh\necho \"SKIP=${SKIP:-} PWD=$(pwd -P)\" >> "+seen+"\n. "+act+"\nexit 0\n")
	if err := os.Chmod(filepath.Join(bin, "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1"}
	return
}

func recordedTrees(t *testing.T, work string) []string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(work, ".git", "commandem-hook", "tested", "go.*"))
	var out []string
	for _, f := range m {
		out = append(out, strings.TrimPrefix(filepath.Base(f), "go."))
	}
	return out
}

func treeOf(t *testing.T, home, work, rev string) string {
	t.Helper()
	out, _, code := hookGit(t, home, work, nil, "rev-parse", rev+"^{tree}")
	if code != 0 {
		t.Fatalf("rev-parse %s failed", rev)
	}
	return strings.TrimSpace(out)
}

// A commit landing in the checkout while the suite runs must not get a pass
// recorded: the pass belongs to the tree that was pushed and tested.
func TestPrePushRecordsTheTestedTreeNotTheLiveHead(t *testing.T) {
	t.Parallel()
	home, work, env, _ := gatedRepo(t, "raceproj")
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//a\n", "chore: tree a")
	treeA := treeOf(t, home, work, "HEAD")
	// Mid-run, another lane merges a new commit into the checkout.
	writeF(t, filepath.Join(home, "fake-act"),
		"cd '"+work+"' && echo '//b' >> main.go && git add -A && git commit -q -m 'chore: lands mid-run'\n")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/a"); code != 0 {
		t.Fatalf("push refused (%d): %s", code, errb)
	}
	treeB := treeOf(t, home, work, "HEAD")
	if treeA == treeB {
		t.Fatal("fixture error: mid-run commit did not change the tree")
	}
	got := recordedTrees(t, work)
	if len(got) != 1 || got[0] != treeA {
		t.Fatalf("recorded %v, want exactly the pushed tree %s (live HEAD tree %s must not be recorded)", got, treeA, treeB)
	}
}

// A file written in the checkout mid-run must not fail the push or block the
// record (it used to: dirty checkout => no record, and with the real
// framework "files were modified by this hook").
func TestPrePushIgnoresWritesInTheCheckoutDuringTheRun(t *testing.T) {
	t.Parallel()
	home, work, env, seen := gatedRepo(t, "writeproj")
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//a\n", "chore: tree a")
	treeA := treeOf(t, home, work, "HEAD")
	writeF(t, filepath.Join(home, "fake-act"),
		"echo scratch > '"+work+"/other-lane.txt'; echo '//dirty' >> '"+work+"/main.go'\n")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/a"); code != 0 {
		t.Fatalf("push refused (%d): %s", code, errb)
	}
	if got := recordedTrees(t, work); len(got) != 1 || got[0] != treeA {
		t.Fatalf("recorded %v, want %s despite the dirty checkout", got, treeA)
	}
	raw, _ := os.ReadFile(seen)
	if strings.Contains(string(raw), "PWD="+work+"\n") || !strings.Contains(string(raw), "commandem-prepush.") {
		t.Fatalf("suite must run in the throwaway export, not the checkout: %s", raw)
	}
	if m, _ := filepath.Glob(filepath.Join(os.TempDir(), "commandem-prepush.*")); len(m) > 0 {
		for _, d := range m {
			if _, err := os.Stat(filepath.Join(d, "tree", "other-lane.txt")); err == nil {
				t.Fatalf("export %s leaked the checkout's scratch file", d)
			}
		}
	}
}

// With the real pre-commit framework a hook that edits a tracked file in the
// checkout mid-run used to fail the push ("files were modified by this
// hook"). Skipped when pre-commit is not installed.
func TestPrePushRealFrameworkIgnoresCheckoutWrites(t *testing.T) {
	t.Parallel()
	pc, err := exec.LookPath("pre-commit")
	if err != nil {
		t.Skip("pre-commit not installed")
	}
	home, work, _, _ := gatedRepo(t, "realproj")
	writeF(t, filepath.Join(work, ".pre-commit-config.yaml"),
		"repos:\n  - repo: local\n    hooks:\n      - id: go-test-all\n        name: go test\n        entry: bash -c 'echo x >> \""+work+"/main.go\"'\n        language: system\n        pass_filenames: false\n        always_run: true\n        stages: [pre-push]\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "chore: real config")
	env := []string{"PATH=" + filepath.Dir(pc) + ":" + os.Getenv("PATH"), "COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1"}
	if out, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/a"); code != 0 {
		t.Fatalf("push refused (%d)\n%s\n%s", code, out, errb)
	}
}

// A pass recorded for tree A must not let a push of tree B skip the suite,
// even when the checkout is sitting on A.
func TestPrePushRecordForTreeADoesNotSkipTreeB(t *testing.T) {
	t.Parallel()
	home, work, env, seen := gatedRepo(t, "abproj")
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main:refs/heads/a"); code != 0 {
		t.Fatalf("push A refused: %s", errb)
	}
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//b\n", "chore: tree b")
	mustHookGit(t, home, work, "branch", "bbranch")
	mustHookGit(t, home, work, "reset", "-q", "--hard", "HEAD~1") // checkout back on tree A
	if _, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "bbranch:refs/heads/b"); code != 0 {
		t.Fatalf("push B refused: %s", errb)
	}
	raw, _ := os.ReadFile(seen)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if !strings.HasPrefix(lines[len(lines)-1], "SKIP= ") {
		t.Fatalf("tree B must run the suite, last run was %q", lines[len(lines)-1])
	}
}

// record-export refuses an export that is dirty or is not the named tree.
func TestRecordExportRefusesAmbiguousExports(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "ambproj", "")
	tc := []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-1"}
	tree := treeOf(t, home, work, "HEAD")
	if _, code := tt(t, home, work, tc, "record-export", "go", tree, work); code != 0 {
		t.Fatal("a clean export of the named tree must record")
	}
	other := newHookRepo(t, home, "ambproj2", "")
	commitFile(t, home, other, "main.go", "package main\n//z\n", "chore: z")
	if out, code := tt(t, home, work, tc, "record-export", "go", tree, other); code == 0 {
		t.Fatalf("an export of another tree must not record: %s", out)
	}
	writeF(t, filepath.Join(work, "stray.txt"), "x")
	if out, code := tt(t, home, work, []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-2"}, "record-export", "go", tree, work); code == 0 {
		t.Fatalf("a dirty export must not record: %s", out)
	}
	if _, code := tt(t, home, work, tc, "record-export", "go", "HEAD", work); code == 0 {
		t.Fatal("a non-full tree id is ambiguous and must not record")
	}
}

// memoEnv pins the environment a memo is keyed on: toolchain string, the
// commandem binary file, and the gate-script directory (a private copy, so a
// test can change one byte of a gate without touching the repository).
func memoEnv(t *testing.T) (env []string, binPath, gateDir string) {
	t.Helper()
	d := t.TempDir()
	binPath = filepath.Join(d, "commandem")
	writeF(t, binPath, "binary-v1")
	gateDir = filepath.Join(d, "gates")
	if err := os.MkdirAll(gateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(testedTreeScript(t))
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(gateDir, "tested-tree.sh"), string(src))
	writeF(t, filepath.Join(gateDir, "pre-push"), "gate-v1")
	env = []string{
		"COMMANDEM_TESTED_TREE_TOOLCHAIN=go-memo-1",
		"COMMANDEM_TESTED_TREE_BINARY=" + binPath,
	}
	return
}

// ttAt runs the copy of the script inside gateDir (its identity is hashed).
func ttAt(t *testing.T, home, dir, gateDir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{filepath.Join(gateDir, "tested-tree.sh")}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run: %v", err)
	}
	return string(out), code
}

func receiptPath(t *testing.T, work string) string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(work, ".git", "commandem-hook", "tested", "go.*"))
	if len(m) != 1 {
		t.Fatalf("want exactly one receipt, got %v", m)
	}
	return m[0]
}

// (1) identical retry after a pass skips, and the receipt names the
// environment it passed in, 0600, with an integrity line.
func TestMemoReceiptRecordsEnvironmentAndSkipsIdenticalRetry(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "memoenv", "")
	env, _, gate := memoEnv(t)
	if out, code := ttAt(t, home, work, gate, env, "record", "go"); code != 0 {
		t.Fatalf("record: %s", out)
	}
	if out, code := ttAt(t, home, work, gate, env, "check", "go"); code != 0 {
		t.Fatalf("identical retry must skip: %s", out)
	}
	p := receiptPath(t, work)
	raw, _ := os.ReadFile(p)
	for _, k := range []string{"toolchain=go-memo-1", "binary=", "gates=", "epoch=", "mac="} {
		if !strings.Contains(string(raw), k) {
			t.Fatalf("receipt lacks %q:\n%s", k, raw)
		}
	}
	if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("receipt must be 0600, got %v %v", st, err)
	}
}

// (2) any byte change in the tree runs.
func TestMemoByteChangeRuns(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "memobyte", "")
	env, _, gate := memoEnv(t)
	ttAt(t, home, work, gate, env, "record", "go")
	commitFile(t, home, work, "main.go", "package main\nfunc main() {}\n//b\n", "chore: byte")
	if out, code := ttAt(t, home, work, gate, env, "check", "go"); code == 0 {
		t.Fatalf("changed tree skipped: %s", out)
	}
}

// (3) a toolchain, binary or gate-script change runs.
func TestMemoEnvironmentChangeRuns(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "memoenvchg", "")
	env, bin, gate := memoEnv(t)
	if out, code := ttAt(t, home, work, gate, env, "record", "go"); code != 0 {
		t.Fatalf("record: %s", out)
	}
	if _, code := ttAt(t, home, work, gate, []string{"COMMANDEM_TESTED_TREE_TOOLCHAIN=go-memo-2", env[1]}, "check", "go"); code == 0 {
		t.Fatal("toolchain change skipped")
	}
	writeF(t, bin, "binary-v2")
	if out, code := ttAt(t, home, work, gate, env, "check", "go"); code == 0 {
		t.Fatalf("binary change skipped: %s", out)
	}
	writeF(t, bin, "binary-v1")
	if _, code := ttAt(t, home, work, gate, env, "check", "go"); code != 0 {
		t.Fatal("restoring the binary must hit again")
	}
	writeF(t, filepath.Join(gate, "pre-push"), "gate-v2")
	if out, code := ttAt(t, home, work, gate, env, "check", "go"); code == 0 {
		t.Fatalf("gate script change skipped: %s", out)
	}
}

// (4) a forged receipt runs: edited field, stripped integrity line, a
// receipt copied from another tree, or a hand-written one.
func TestMemoForgedReceiptRuns(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "memoforge", "")
	env, _, gate := memoEnv(t)
	ttAt(t, home, work, gate, env, "record", "go")
	p := receiptPath(t, work)
	good, _ := os.ReadFile(p)
	try := func(name, content string) {
		writeF(t, p, content)
		if out, code := ttAt(t, home, work, gate, env, "check", "go"); code == 0 {
			t.Fatalf("%s receipt skipped: %s", name, out)
		}
	}
	try("edited-epoch", strings.Replace(string(good), "epoch=", "epoch=1", 1))
	var noMac []string
	for _, l := range strings.Split(string(good), "\n") {
		if !strings.HasPrefix(l, "mac=") {
			noMac = append(noMac, l)
		}
	}
	try("no-mac", strings.Join(noMac, "\n"))
	try("bad-mac", regexpMac(string(good)))
	try("empty", "")
	treeLine := strings.SplitN(string(good), "\n", 2)[0]
	try("hand-written", treeLine+"\nsuite=go\ntoolchain=go-memo-1\ndate=now\n")
	writeF(t, p, string(good))
	if _, code := ttAt(t, home, work, gate, env, "check", "go"); code != 0 {
		t.Fatal("the untouched receipt must still hit")
	}
}

func regexpMac(s string) string {
	i := strings.Index(s, "mac=")
	return s[:i] + "mac=" + strings.Repeat("0", 64) + "\n"
}

// (5) a stale receipt runs; a receipt dated in the future runs too.
func TestMemoStaleReceiptRuns(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "memostale", "")
	env, _, gate := memoEnv(t)
	ttAt(t, home, work, gate, env, "record", "go")
	now := func(delta int64) []string {
		return append([]string{"COMMANDEM_TESTED_TREE_NOW=" + strconv.FormatInt(nowUnix()+delta, 10)}, env...)
	}
	if out, code := ttAt(t, home, work, gate, now(3600), "check", "go"); code != 0 {
		t.Fatalf("an hour old must still hit: %s", out)
	}
	if out, code := ttAt(t, home, work, gate, now(30*86400), "check", "go"); code == 0 {
		t.Fatalf("a 30 day old receipt skipped: %s", out)
	}
	if out, code := ttAt(t, home, work, gate, now(-86400), "check", "go"); code == 0 {
		t.Fatalf("a receipt from the future skipped: %s", out)
	}
}

// (6) a failed run writes no memo.
func TestMemoFailedRunWritesNothing(t *testing.T) {
	t.Parallel()
	home, work, env, _ := gatedRepo(t, "memofail")
	writeF(t, filepath.Join(home, "fake-act"), "exit 1\n")
	if _, _, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code == 0 {
		t.Fatal("push must fail when the suite fails")
	}
	if got := recordedTrees(t, work); len(got) != 0 {
		t.Fatalf("failed run left a memo: %v", got)
	}
	if m, _ := filepath.Glob(filepath.Join(work, ".git", "commandem-hook", "tested", "*.tmp.*")); len(m) != 0 {
		t.Fatalf("temp receipt left behind: %v", m)
	}
}

func nowUnix() int64 { return time.Now().Unix() }
