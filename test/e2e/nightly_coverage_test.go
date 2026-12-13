package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Mission m-e0a9666c "Test harness: no false greens".

// nightlyFixture is a tiny repo with the real nightly scripts, a fake
// commandem (slot run executes; roadmap --set is logged) and a Makefile whose
// test and swift-test-full targets a test scripts.
func nightlyFixture(t *testing.T, makefile string) (home, work, support, steps string, env []string) {
	t.Helper()
	home = t.TempDir()
	work = filepath.Join(home, "repo")
	support = filepath.Join(home, "support")
	for _, d := range []string{work, support, filepath.Join(home, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustHookGit(t, home, work, "init", "-q", "-b", "main")
	mustHookGit(t, home, work, "config", "user.email", "t@e.com")
	mustHookGit(t, home, work, "config", "user.name", "t")
	copyScopeScripts(t, work, "scripts/nightly-suite.sh", "scripts/nightly-swift.sh",
		"scripts/git-hooks/background-suite.sh", "scripts/git-hooks/tested-tree.sh")
	commitFile(t, home, work, "Makefile", makefile, "chore: fixture")
	steps = filepath.Join(home, "fake-commandem.log")
	writeF(t, filepath.Join(home, "bin", "commandem"), `#!/bin/sh
case "$1" in
slot) shift; while [ "$1" != -- ]; do shift; done; shift; exec "$@" ;;
roadmap)
  case " $* " in
  *" --json "*) echo '{"missions":[{"id":"m-now","status":"now"}]}' ;;
  *) echo "$*" >> "`+steps+`" ;;
  esac ;;
esac
exit 0
`)
	if err := os.Chmod(filepath.Join(home, "bin", "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	env = []string{"PATH=" + filepath.Join(home, "bin") + ":" + os.Getenv("PATH"), "HOME=" + home,
		"COMMANDEM_SUPPORT_DIR=" + support, "COMMANDEM_NIGHTLY_LOG_DIR=" + filepath.Join(home, "logs"),
		"COMMANDEM_TESTED_TREE_TOOLCHAIN=tc-nightly"}
	return
}

func runNightly(t *testing.T, work string, env []string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(work, "scripts", "nightly-suite.sh"), work)
	cmd.Dir = work
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

const swiftMakefile = "test:\n\t@echo ok\n" +
	"swift-test-batch-vm:\n\t@touch swift-ran\n" +
	"\t@if [ \"$$COMMANDEM_PLANT_TEST_FAILURE\" = 1 ]; then echo \"Test Case '-[PlantedFailureControlTests testPlantedFailureOnlyWhenRequested]' failed (0.1 seconds).\"; exit 1; fi\n"

// (1) The nightly runs the Swift cohort, a planted Swift failure goes red and
// files an owner step, a green run records its own last_green, and a
// swift-full memo for the same tree is read (the cohort is then reported as
// covered by that memo, never as a fresh pass).
func TestNightlyRunsSwiftCohortAndPlantedFailureIsRecordedWithoutOwnerStep(t *testing.T) {
	skipUnlessDarwin(t, "the nightly Swift step and Tart VM batch")
	_, work, support, steps, env := nightlyFixture(t, swiftMakefile)

	out, code := runNightly(t, work, append([]string{"COMMANDEM_PLANT_TEST_FAILURE=1"}, env...))
	if code == 0 {
		t.Fatalf("a planted Swift failure must fail the nightly:\n%s", out)
	}
	// A planted failure is recorded (no last_green below, failing names in the
	// output) and files NO owner step: no roadmap call reaches the steps file.
	if raw, err := os.ReadFile(steps); err == nil && strings.Contains(string(raw), "--add-task") {
		t.Fatalf("a failed nightly must file no owner step:\n%s", raw)
	}
	if !strings.Contains(out, "PlantedFailureControlTests") {
		t.Fatalf("the failure output must name the planted test:\n%s", out)
	}
	if st, _ := os.ReadFile(filepath.Join(support, "nightly-swift.json")); strings.Contains(string(st), "last_green") {
		t.Fatalf("a red Swift run must not record last_green:\n%s", st)
	}

	// Green run: Swift ran, own last_green written, own result line in the log.
	_ = os.Remove(steps)
	out, code = runNightly(t, work, env)
	if code != 0 {
		t.Fatalf("green nightly failed (%d):\n%s", code, out)
	}
	if st, _ := os.ReadFile(filepath.Join(support, "nightly-swift.json")); !strings.Contains(string(st), `"last_green"`) {
		t.Fatalf("a green Swift run must record its own last_green:\n%s", st)
	}
	logs, _ := filepath.Glob(filepath.Join(filepath.Dir(work), "logs", "*"))
	var all string
	for _, l := range logs {
		b, _ := os.ReadFile(l)
		all += string(b)
	}
	if !strings.Contains(all, "nightly-swift: result=pass ") {
		t.Fatalf("the log needs its own swift result line:\n%s", all)
	}
	if _, err := os.Stat(steps); err == nil {
		t.Fatal("a green run must file no owner step")
	}
}

// A failed Swift batch leaves its failing test names in the durable log: the
// scratch checkout (and its menubar/.swift-batch-vm) is deleted on exit, and
// summary.txt only counts failures (2026-12-10: 3 failures, none named).
func TestNightlyKeepsFailingSwiftTestNamesAfterCleanup(t *testing.T) {
	skipUnlessDarwin(t, "the nightly Swift step and Tart VM batch")
	mk := "test:\n\t@echo ok\n" +
		"swift-test-batch-vm:\n\t@mkdir -p menubar/.swift-batch-vm\n" +
		"\t@printf '%s\\n' \"/x/FooTests.swift:12: error: -[App.FooTests testAlpha] : XCTAssertEqual failed: (a) is not equal to (b)\" \"Test Case '-[App.FooTests testAlpha]' failed (0.1 seconds).\" \"Test Case '-[App.BarTests testBeta]' failed (0.2 seconds).\" \"Test Case '-[App.BarTests testOk]' passed (0.2 seconds).\" > menubar/.swift-batch-vm/ordinary.log\n" +
		"\t@echo 'guest: cohort ordinary exit 1 (1 passed, 2 failed)' > menubar/.swift-batch-vm/summary.txt\n\t@exit 1\n"
	home, work, _, _, env := nightlyFixture(t, mk)
	if out, code := runNightly(t, work, env); code == 0 {
		t.Fatalf("a failing Swift batch must fail the nightly:\n%s", out)
	}
	logs, _ := filepath.Glob(filepath.Join(home, "logs", "*"))
	var all string
	for _, l := range logs {
		if b, err := os.ReadFile(l); err == nil {
			all += string(b)
		}
	}
	for _, want := range []string{"nightly-swift: failed App.FooTests/testAlpha", "nightly-swift: failed App.BarTests/testBeta",
		"nightly-swift: first-assertion App.FooTests/testAlpha: ", "XCTAssertEqual failed", "nightly-swift: summary guest: cohort ordinary exit 1"} {
		if !strings.Contains(all, want) {
			t.Fatalf("durable log missing %q after cleanup:\n%s", want, all)
		}
	}
	if strings.Contains(all, "failed App.BarTests/testOk") {
		t.Fatalf("a passing test must not be named as failed:\n%s", all)
	}
	kept, _ := filepath.Glob(filepath.Join(home, "logs", "*.swift-batch-vm", "ordinary.log"))
	if len(kept) != 1 {
		t.Fatalf("the cohort log must be copied under the log dir, got %v", kept)
	}
}

func TestNightlySwiftIsCoveredBySwiftFullMemoForTheSameTree(t *testing.T) {
	skipUnlessDarwin(t, "the nightly Swift step and Tart VM batch")
	home, work, _, _, env := nightlyFixture(t, swiftMakefile)
	cmd := exec.Command("bash", filepath.Join(work, "scripts", "git-hooks", "tested-tree.sh"), "record", "swift-full")
	cmd.Dir = work
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("record swift-full: %v %s", err, out)
	}
	out, code := runNightly(t, work, env)
	if code != 0 {
		t.Fatalf("nightly failed (%d):\n%s", code, out)
	}
	logs, _ := filepath.Glob(filepath.Join(home, "logs", "*"))
	var all string
	for _, l := range logs {
		b, _ := os.ReadFile(l)
		all += string(b)
	}
	if !strings.Contains(all, "nightly-swift: result=pass-by-memo ") {
		t.Fatalf("expected pass-by-memo line:\n%s", all)
	}
}

// (3) The flaky-test ledger classifies a flaky test, a real failure and a
// pass-on-retry apart, and treats quarantine entries as expiring.
func ledgerFixture(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	ev := func(action, test string) string {
		return `{"Action":"` + action + `","Package":"ex.com/p","Test":"` + test + `"}` + "\n"
	}
	// Same commit, two runs: TestFlaky fails then passes; TestReal fails both.
	writeF(t, filepath.Join(dir, "aaaaaaaaa1.R1.test.jsonl"), ev("fail", "TestFlaky")+ev("fail", "TestReal")+ev("pass", "TestSteady"))
	writeF(t, filepath.Join(dir, "aaaaaaaaa1.R2.test.jsonl"), ev("pass", "TestFlaky")+ev("fail", "TestReal")+ev("pass", "TestSteady"))
	// Another commit, one run: TestOnce fails once (retry decides).
	writeF(t, filepath.Join(dir, "bbbbbbbbb2.R1.test.jsonl"), ev("fail", "TestOnce")+ev("pass", "TestSteady"))
	return
}

func runLedger(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	root := scopeRepoRoot(t)
	script := filepath.Join(root, "scripts", "flaky-ledger.py")
	// The ledger runs in a subprocess. Register its source with the Go
	// test cache so changes to the classifier rerun its fixture tests.
	f, err := os.Open(script)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", append([]string{script}, args...)...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func TestFlakyLedgerClassifiesFlakyRealAndRetry(t *testing.T) {
	t.Parallel()
	dir := ledgerFixture(t)
	fake := filepath.Join(t.TempDir(), "go")
	// Fake go: TestOnce passes on retry, everything else fails.
	writeF(t, fake, "#!/bin/sh\ncase \"$*\" in *TestOnce*) echo ok; exit 0 ;; esac\necho FAIL; exit 1\n")
	if err := os.Chmod(fake, 0o755); err != nil {
		t.Fatal(err)
	}
	out, code := runLedger(t, []string{"COMMANDEM_FLAKY_GO=" + fake}, "--rerun", "--repo", dir, dir)
	for _, want := range []string{
		"flaky ex.com/p TestFlaky sha=aaaaaaaaa",
		"failed ex.com/p TestReal sha=aaaaaaaaa",
		"passed-on-retry ex.com/p TestOnce sha=bbbbbbbbb",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("ledger lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "TestSteady") {
		t.Fatalf("a steady test must not be listed:\n%s", out)
	}
	if strings.Contains(out, "flaky ex.com/p TestReal") || strings.Contains(out, "failed ex.com/p TestFlaky") {
		t.Fatalf("misclassified:\n%s", out)
	}
	if code != 1 {
		t.Fatalf("a real failure must exit 1, got %d:\n%s", code, out)
	}
	// Only the retry-pass and flaky states: never green (exit 3), never red.
	only := t.TempDir()
	writeF(t, filepath.Join(only, "cccccccc3.R1.test.jsonl"), `{"Action":"fail","Package":"ex.com/p","Test":"TestOnce"}`+"\n")
	out, code = runLedger(t, []string{"COMMANDEM_FLAKY_GO=" + fake}, "--rerun", "--repo", only, only)
	if code != 3 || !strings.Contains(out, "passed-on-retry") {
		t.Fatalf("passed-on-retry alone must exit 3 (not green), got %d:\n%s", code, out)
	}
}

func TestFlakyLedgerQuarantineExpires(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeF(t, filepath.Join(dir, "dddddddd4.R1.test.jsonl"), `{"Action":"fail","Package":"ex.com/p","Test":"TestQ"}`+"\n")
	q := filepath.Join(t.TempDir(), "quarantine.json")
	writeF(t, q, `{"entries":[{"package":"ex.com/p","test":"TestQ","expires":"2026-12-31","reason":"x"}]}`)
	out, code := runLedger(t, nil, "--quarantine", q, "--today", "2026-12-10", dir)
	if code != 3 || !strings.Contains(out, "quarantined ex.com/p TestQ") {
		t.Fatalf("live quarantine: want exit 3 and a quarantined line, got %d:\n%s", code, out)
	}
	out, code = runLedger(t, nil, "--quarantine", q, "--today", "2027-01-02", dir)
	if code != 1 || !strings.Contains(out, "quarantine-expired ex.com/p TestQ") {
		t.Fatalf("expired quarantine must fail, got %d:\n%s", code, out)
	}
	writeF(t, q, `{"entries":[{"package":"ex.com/p","test":"TestQ","reason":"no expiry"}]}`)
	out, code = runLedger(t, nil, "--quarantine", q, "--today", "2026-12-10", dir)
	if code != 2 || !strings.Contains(out, "expires") {
		t.Fatalf("an entry without an expiry must be refused (exit 2), got %d:\n%s", code, out)
	}
}

// The nightly checkout lives under the home directory, not TMPDIR: the Tart
// guest (scripts/swift-test-batch-guest.sh) refuses a host checkout path
// outside /Users/*/*/*, so a TMPDIR checkout made the Swift phase a harness
// failure (2026-12-10 HEAD suite, decee01c9: "invalid host checkout path").
func TestNightlyChecksOutUnderTheHomeCache(t *testing.T) {
	skipUnlessDarwin(t, "the nightly Swift step and Tart VM batch")
	home, work, _, _, env := nightlyFixture(t, "test:\n\t@echo ok\nswift-test-batch-vm:\n\t@pwd -P > \"$$HOME/swift-cwd\"\n")
	runNightly(t, work, env)
	got, err := os.ReadFile(filepath.Join(home, "swift-cwd"))
	if err != nil {
		t.Fatalf("the Swift step never ran: %v", err)
	}
	root, _ := filepath.EvalSymlinks(filepath.Join(home, "Library", "Caches", "commandem", "nightly"))
	cwd := strings.TrimSpace(string(got))
	if root == "" || !strings.HasPrefix(cwd, root+string(filepath.Separator)) {
		t.Fatalf("nightly checkout %q is not under the home cache %q", cwd, filepath.Join(home, "Library", "Caches", "commandem", "nightly"))
	}
}
