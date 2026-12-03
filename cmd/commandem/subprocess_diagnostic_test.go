package main

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAdmiralOwnerStepRoadmapFailureRedactsToolOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake roadmap command")
	}
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	markers := subprocessDiagnosticMarkers()
	cmd := exec.Command("/bin/sh", "-c", `printf '%s\n' "fixture refusal: $1" >&2; exit 17`, "roadmap-fixture", subprocessDiagnosticFixtureText(markers))
	err := admiralRunOwnerStepRoadmap(cmd)
	assertSubprocessDiagnostic(t, err, "Review the owner step in Plan", append(markers, "fixture refusal")...)
	if !strings.Contains(err.Error(), "exit status 17") {
		t.Error("owner-step diagnostic lost the child exit status")
	}

	if err := admiralRunOwnerStepRoadmap(exec.Command("/bin/sh", "-c", "exit 0")); err != nil {
		t.Error("successful roadmap command must still succeed")
	}
}

func TestAutopilotMergeFailureRedactsToolOutputAndKeepsBranch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake git command")
	}
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	markers := subprocessDiagnosticMarkers()
	root := t.TempDir()
	calls := filepath.Join(root, "git-calls")
	t.Setenv("COMMANDEM_TEST_MERGE_CALLS", calls)
	t.Setenv("COMMANDEM_TEST_MERGE_DIAGNOSTIC", subprocessDiagnosticFixtureText(markers))
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeCommitTest(t, filepath.Join(root, "git"), `#!/bin/sh
printf '%s\n' "$3" >> "$COMMANDEM_TEST_MERGE_CALLS"
if [ "$3" != merge ] || [ "$4" != --ff-only ] || [ "$5" != fixture-side ]; then
  exit 91
fi
printf '%s\n' "fixture refusal: $COMMANDEM_TEST_MERGE_DIAGNOSTIC" >&2
exit 17
`, 0o700)
	err := mergeWorktreeBranch(root, "fixture-side")
	assertSubprocessDiagnostic(t, err, "Review the branch and checkout state", append(markers, "fixture refusal", "fixture-side")...)
	if err == nil || !strings.Contains(err.Error(), "exit status 17") {
		t.Error("merge diagnostic lost the child exit status")
	}
	data, readErr := os.ReadFile(calls)
	if readErr != nil || string(data) != "merge\n" {
		t.Fatal("failed fast-forward must attempt the merge once and leave the branch")
	}
}

func assertSubprocessDiagnostic(t *testing.T, err error, next string, markers ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("fixture child failure was not returned")
	}
	text := err.Error()
	for _, marker := range markers {
		if strings.Contains(text, marker) {
			t.Error("diagnostic exposed a planted private value")
		}
	}
	if !strings.Contains(text, next) {
		t.Error("diagnostic omitted the recovery hint")
	}
}

func subprocessDiagnosticMarkers() []string {
	return []string{
		base64.StdEncoding.EncodeToString([]byte("fixture-user:fixture-pass")),
		"fixture-user:fixture%2Bprivate",
		"opaque-fixture-92f7",
	}
}

func TestAdmiralOwnerStepRoadmapStartFailureKeepsPathPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture-missing-executable")
	err := admiralRunOwnerStepRoadmap(exec.Command(path))
	assertSubprocessDiagnostic(t, err, "process could not start", path, filepath.Base(path))
}

func subprocessDiagnosticFixtureText(markers []string) string {
	return "Authorization: Basic " + markers[0] +
		" https://" + markers[1] + "@fixture.invalid/resource " + markers[2]
}
