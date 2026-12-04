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
	"swift-test-full:\n\t@touch swift-ran\n" +
	"\t@if [ \"$$COMMANDEM_PLANT_TEST_FAILURE\" = 1 ]; then echo \"Test Case '-[PlantedFailureControlTests testPlantedFailureOnlyWhenRequested]' failed (0.1 seconds).\"; exit 1; fi\n"

// (1) The nightly runs the Swift cohort, a planted Swift failure goes red and
// files an owner step, a green run records its own last_green, and a
// swift-full memo for the same tree is read (the cohort is then reported as
// covered by that memo, never as a fresh pass).
func TestNightlyRunsSwiftCohortAndPlantedFailureFilesOwnerStep(t *testing.T) {
	_, work, support, steps, env := nightlyFixture(t, swiftMakefile)

	out, code := runNightly(t, work, append([]string{"COMMANDEM_PLANT_TEST_FAILURE=1"}, env...))
	if code == 0 {
		t.Fatalf("a planted Swift failure must fail the nightly:\n%s", out)
	}
	raw, _ := os.ReadFile(steps)
	for _, want := range []string{"--task-state ask", "--step-kind task", "swift", "PlantedFailureControlTests"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("owner step missing %q:\n%s", want, raw)
		}
	}
	if st, _ := os.ReadFile(filepath.Join(support, "nightly-swift.json")); strings.Contains(string(st), "last_green") {
		t.Fatalf("a red Swift run must not record last_green:\n%s", st)
	}

	// Green run: Swift ran, own last_green written, own result line in the log.
	if err := os.Remove(steps); err != nil {
		t.Fatal(err)
	}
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

func TestNightlySwiftIsCoveredBySwiftFullMemoForTheSameTree(t *testing.T) {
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
