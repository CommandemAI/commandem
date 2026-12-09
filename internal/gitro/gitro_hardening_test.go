package gitro

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A read-only observer must never run a repository's own fsmonitor command or
// hooks: an agent that can write the repository's config could otherwise make
// the app's status poll execute its code.
func TestApplyDoesNotRunRepositoryFsmonitor(t *testing.T) {
	dir := StaleRepo(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "fsm.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "config", "core.fsmonitor", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// Control: an unprotected status runs the planted command.
	plain := exec.Command("git", "-C", dir, "status", "--porcelain")
	if out, err := plain.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Skipf("this git does not run core.fsmonitor commands here; the control cannot discriminate: %v", err)
	}
	_ = os.Remove(marker)
	// A caller's own GIT_CONFIG_COUNT entries must survive.
	cmd := exec.Command("git", "-C", dir, "status", "--porcelain")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.quotepath", "GIT_CONFIG_VALUE_0=false")
	Apply(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("gitro.Apply let the repository's fsmonitor command run")
	}
	count := 0
	for _, e := range cmd.Env {
		if strings.HasPrefix(e, "GIT_CONFIG_COUNT=") {
			count++
			if e != "GIT_CONFIG_COUNT=3" {
				t.Fatalf("expected the caller's entry plus two overrides, got %s", e)
			}
		}
	}
	if count != 1 {
		t.Fatalf("GIT_CONFIG_COUNT appears %d times", count)
	}
}
