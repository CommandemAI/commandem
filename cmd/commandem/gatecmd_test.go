package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 2026-09-24: mission 542's approve run, launched from the menubar app,
// failed its verify gate with "sh: go: command not found" -- launchd's GUI
// PATH has no Homebrew or ~/go/bin -- even though the agent's work had
// landed and passed. A gate must resolve the same tools a shell would.
func TestGateCommandResolvesToolsUnderAGUIMinimalPATH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, "go", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "gate-probe-tool"), []byte("#!/bin/sh\necho probe-ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin") // what a GUI-launched process inherits
	out, err := gateCommand(context.Background(), t.TempDir(), "gate-probe-tool").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "probe-ok") {
		t.Fatalf("gate could not find a ~/go/bin tool under a minimal PATH: err=%v out=%q", err, out)
	}
}

func TestGateEnvPrependsToolDirsAndKeepsInheritedPath(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	env := gateEnv([]string{"FOO=1", "PATH=/usr/bin:/opt/homebrew/bin:/custom"})
	var path string
	count := 0
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want exactly one PATH entry, got %d", count)
	}
	parts := strings.Split(path, ":")
	has := func(d string) bool {
		for _, p := range parts {
			if p == d {
				return true
			}
		}
		return false
	}
	for _, want := range []string{"/opt/homebrew/bin", "/home/u/go/bin", "/usr/bin", "/custom"} {
		if !has(want) {
			t.Errorf("PATH %q missing %s", path, want)
		}
	}
	n := 0
	for _, p := range parts {
		if p == "/opt/homebrew/bin" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("PATH %q should not duplicate /opt/homebrew/bin", path)
	}
	if env[0] != "FOO=1" {
		t.Errorf("non-PATH env not preserved: %v", env)
	}
}
