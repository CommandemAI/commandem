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

// No false greens for the full suite (Mission m-e0a9666c).
//
//  1. A killed or verdict-less full-suite run is recorded as `inconclusive`:
//     never green, never closed, and it does not move last_green.
//  2. A push to main is refused when last_green is stale: older than 36 hours
//     (the nightly at 03:00 plus one missed night and a half-day of grace) or
//     more than 24 landings behind (about two days at the measured 13
//     landings/day, so a daytime-deferred suite does not block ordinary
//     pushes). Both bounds can be overridden for a deliberate exception.

func suiteState(t *testing.T, support, body string) {
	t.Helper()
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(support, "prepush-full-suite.json"), body)
}

func suiteScript(t *testing.T, work string) string {
	t.Helper()
	copyScopeScripts(t, work, "scripts/git-hooks/background-suite.sh", "scripts/nightly-suite.sh",
		"scripts/launchd/com.scarcrux.commandem.nightly-suite.plist")
	return filepath.Join(work, "scripts", "git-hooks", "background-suite.sh")
}

func runSuiteScript(t *testing.T, script, support string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = filepath.Dir(filepath.Dir(filepath.Dir(script)))
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "COMMANDEM_SUPPORT_DIR=" + support}
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return string(out), code
}

func greenState(at time.Time, landings int) string {
	ts := at.UTC().Format("2006-01-02T15:04:05Z")
	return `{"schema":1,"landings_since_green":` + strconv.Itoa(landings) + `,"last_green":{"sha":"abc","at":"` + ts + `","label":"nightly"}}`
}

func TestFreshnessRefusesStaleGreenAndPassesFreshOne(t *testing.T) {
	work := t.TempDir()
	support := filepath.Join(t.TempDir(), "support")
	script := suiteScript(t, work)

	suiteState(t, support, greenState(time.Now().Add(-40*time.Hour), 0))
	out, code := runSuiteScript(t, script, support, "freshness")
	if code == 0 || !strings.Contains(out, "stale") || !strings.Contains(out, "36") {
		t.Fatalf("a 40-hour-old last_green must be stale (exit %d): %s", code, out)
	}
	suiteState(t, support, greenState(time.Now().Add(-2*time.Hour), 30))
	out, code = runSuiteScript(t, script, support, "freshness")
	if code == 0 || !strings.Contains(out, "landings") {
		t.Fatalf("30 landings since the last green must be stale (exit %d): %s", code, out)
	}
	suiteState(t, support, greenState(time.Now().Add(-2*time.Hour), 3))
	if out, code = runSuiteScript(t, script, support, "freshness"); code != 0 {
		t.Fatalf("a fresh last_green must pass (exit %d): %s", code, out)
	}
	// No state at all: freshness cannot be judged, so the push fails closed
	// (audit 2026-12-06: a missing file used to pass silently).
	if out, code = runSuiteScript(t, script, filepath.Join(t.TempDir(), "none"), "freshness"); code == 0 || !strings.Contains(out, "no state file") {
		t.Fatalf("no state file must refuse (exit %d): %s", code, out)
	}
}

// A FAILED full run after the last green blocks freshness until a later pass
// (audit 2026-12-06: only age, landing count or an inconclusive run used to
// block, so a red nightly let pushes through). A pass clears it.
func TestFreshnessRefusesAfterAFailedFullRun(t *testing.T) {
	work := t.TempDir()
	support := filepath.Join(t.TempDir(), "support")
	script := suiteScript(t, work)
	suiteState(t, support, greenState(time.Now().Add(-2*time.Hour), 1))
	if out, code := runSuiteScript(t, script, support, "record", "def", "fail", "log", "nightly"); code != 0 {
		t.Fatalf("record fail: exit %d %s", code, out)
	}
	out, code := runSuiteScript(t, script, support, "freshness")
	if code == 0 || !strings.Contains(out, "failed") {
		t.Fatalf("a failed full run after the last green must refuse (exit %d): %s", code, out)
	}
	if _, code := runSuiteScript(t, script, support, "record", "ghi", "pass", "log", "nightly"); code != 0 {
		t.Fatal("record pass")
	}
	if out, code = runSuiteScript(t, script, support, "freshness"); code != 0 {
		t.Fatalf("a later pass must clear the failed run (exit %d): %s", code, out)
	}
}

func TestInconclusiveRunNeverMovesLastGreen(t *testing.T) {
	work := t.TempDir()
	support := filepath.Join(t.TempDir(), "support")
	script := suiteScript(t, work)
	suiteState(t, support, greenState(time.Now().Add(-2*time.Hour), 1))
	if out, code := runSuiteScript(t, script, support, "record", "def", "inconclusive", "log", "nightly"); code != 0 {
		t.Fatalf("record inconclusive: exit %d %s", code, out)
	}
	state, _ := os.ReadFile(filepath.Join(support, "prepush-full-suite.json"))
	s := string(state)
	if !strings.Contains(s, `"inconclusive": {`) {
		t.Fatalf("an inconclusive run must be recorded as a queued-for-rerun marker:\n%s", s)
	}
	if got, _ := runSuiteScript(t, script, support, "last-green"); strings.TrimSpace(got) != "abc" {
		t.Fatalf("last_green must stay abc, got %q:\n%s", got, s)
	}
	// A later conclusive pass clears the inconclusive marker.
	if _, code := runSuiteScript(t, script, support, "record", "ghi", "pass", "log", "nightly"); code != 0 {
		t.Fatal("record pass")
	}
	state, _ = os.ReadFile(filepath.Join(support, "prepush-full-suite.json"))
	if strings.Contains(string(state), `"inconclusive"`) || !strings.Contains(string(state), `"sha": "ghi"`) {
		t.Fatalf("a pass must clear the inconclusive marker and become last_green:\n%s", state)
	}
}

func TestNightlyKilledRunIsInconclusiveNotGreenNorFailedStep(t *testing.T) {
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
	suiteScript(t, work)
	// The suite is killed outright: no test verdict, shell status 137 ("Killed: 9").
	commitFile(t, home, work, "Makefile", "test:\n\t@echo starting\n\t@kill -9 $$$$\n", "chore: killed suite")
	steps := filepath.Join(home, "steps.log")
	writeF(t, filepath.Join(home, "bin", "commandem"), `#!/bin/sh
case "$1" in
slot) shift; while [ "$1" != -- ]; do shift; done; shift; exec "$@" ;;
roadmap) echo "$*" >> "`+steps+`"; case " $* " in *" --json "*) echo '{"missions":[{"id":"m-x","status":"now"}]}' ;; esac ;;
esac
exit 0
`)
	if err := os.Chmod(filepath.Join(home, "bin", "commandem"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", filepath.Join(work, "scripts", "nightly-suite.sh"), work)
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + home, "PATH=" + filepath.Join(home, "bin") + ":" + os.Getenv("PATH"),
		"COMMANDEM_SUPPORT_DIR=" + support, "COMMANDEM_NIGHTLY_LOG_DIR=" + filepath.Join(home, "logs")}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("a killed suite must not exit 0:\n%s", out)
	}
	if !strings.Contains(string(out), "INCONCLUSIVE") {
		t.Fatalf("the run must say INCONCLUSIVE:\n%s", out)
	}
	state, _ := os.ReadFile(filepath.Join(support, "prepush-full-suite.json"))
	if !strings.Contains(string(state), `"result": "inconclusive"`) || strings.Contains(string(state), `"last_green"`) {
		t.Fatalf("recorded as inconclusive with no last_green:\n%s", state)
	}
	if raw, _ := os.ReadFile(steps); strings.Contains(string(raw), "--add-task") && strings.Contains(string(raw), "failed at") {
		t.Fatalf("a killed run is not a test failure; no 'failed' owner step:\n%s", raw)
	}
}

// The hook itself: an old last_green refuses a push to main and names how to
// get a green; a fresh one passes (same push).
func TestPrePushRefusesPushToMainOnStaleGreen(t *testing.T) {
	home := t.TempDir()
	work := newHookRepo(t, home, "freshproj", "")
	copyScopeScripts(t, work, "scripts/git-hooks/background-suite.sh", "scripts/launchd/com.scarcrux.commandem.nightly-suite.plist")
	support := filepath.Join(home, "support")
	commitFile(t, home, work, "x.go", "package main\n", "chore: one")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + support}

	suiteState(t, support, greenState(time.Now().Add(-50*time.Hour), 0))
	_, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main")
	if code == 0 {
		t.Fatalf("a push to main with a 50-hour-old last_green must be refused")
	}
	for _, w := range []string{"last_green", "background-suite.sh run", "COMMANDEM_SKIP_FRESH_GREEN_CHECK"} {
		if !strings.Contains(errb, w) {
			t.Errorf("refusal must name %q\n%s", w, errb)
		}
	}
	suiteState(t, support, greenState(time.Now().Add(-1*time.Hour), 0))
	if out, errb, code := hookGit(t, home, work, env, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("a fresh last_green must let the push through (exit %d)\n%s\n%s", code, out, errb)
	}
}
