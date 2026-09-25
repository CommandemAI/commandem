package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutopilotProtectFileRequiresMechanicalSandbox(t *testing.T) {
	roleFixture(t, "")
	code, _, diag := roleVerb(t, "autopilot", "role-fixture", "goal", "--yes", "--protect-file", "*_test.go")
	if code != 2 || !strings.Contains(diag, "--protect-file requires --sandbox") {
		t.Fatalf("code=%d diag=%q", code, diag)
	}
}

func TestResolveProtectedFilesForRunRefusesMissingAndEscapingPaths(t *testing.T) {
	runDir := t.TempDir()
	inside := filepath.Join(runDir, "suite_test.go")
	if err := os.WriteFile(inside, []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths, relative, err := resolveProtectedFilesForRun([]string{"*_test.go"}, runDir)
	if err != nil || len(paths) != 1 || len(relative) != 1 || relative[0] != "suite_test.go" {
		t.Fatalf("resolved=%v relative=%v err=%v", paths, relative, err)
	}
	if _, _, err := resolveProtectedFilesForRun([]string{"missing_test.go"}, runDir); err == nil || !strings.Contains(err.Error(), "matched no existing paths") {
		t.Fatalf("missing pattern error = %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside_test.go")
	if err := os.WriteFile(outside, []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveProtectedFilesForRun([]string{outside}, runDir); err == nil || !strings.Contains(err.Error(), "escapes the run directory") {
		t.Fatalf("outside pattern error = %v", err)
	}
}
