package agentpolicy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditShellWhitespaceStillMatchesGuard(t *testing.T) {
	for _, tc := range []struct {
		command, name string
		floor         bool
	}{
		{"git\tpush origin main", "git push", false},
		{"git  \t rebase topic", "git rebase", true},
		{"aws\tsts get-caller-identity", "aws", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := strings.Fields(tc.command)[0]
			// Only an owned fake executable runs; no Git push, provider or network.
			if err := os.WriteFile(filepath.Join(dir, bin), []byte("#!/bin/sh\nprintf '%s\\n' \"$1\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", "-c", tc.command)
			cmd.Env = append(os.Environ(), "PATH="+dir)
			got, err := cmd.Output()
			if err != nil || strings.TrimSpace(string(got)) != strings.Fields(tc.command)[1] {
				t.Fatalf("shell did not deliver the intended argv: %v", err)
			}
			matcher := MatchElevatedTool
			if tc.floor {
				matcher = MatchFloorTool
			}
			if name, ok := matcher("Bash", tc.command); !ok || name != tc.name {
				t.Errorf("shell-delivered command missed guard: matched=%v name=%q", ok, name)
			}
		})
	}
}

func TestAuditShellExecutableCaseCannotBypassGuard(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nprintf '%s\\n' \"$1\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// This bypass concerns a case-insensitive executable filesystem, not an
	// invented upper-case Git subcommand. No real Git process is involved.
	if _, err := os.Stat(filepath.Join(dir, "GIT")); err != nil {
		t.Skip("fixture filesystem has case-sensitive executable names")
	}
	cmd := exec.Command("/bin/sh", "-c", "GIT push origin main")
	cmd.Env = append(os.Environ(), "PATH="+dir)
	got, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(got)) != "push" {
		t.Fatal("case alias did not deliver the real lower-case subcommand")
	}
	if name, ok := MatchElevatedTool("Bash", "GIT push origin main"); !ok || name != "git push" {
		t.Error("executable case alias bypasses guard")
	}
}
