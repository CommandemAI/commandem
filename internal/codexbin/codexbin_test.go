package codexbin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMinimalPATHLaunch(t *testing.T) {
	d := t.TempDir()
	bin := filepath.Join(d, "codex")
	// env must find a sibling interpreter even when the parent cannot.
	for name, body := range map[string]string{
		"codex":              "#!/usr/bin/env codex-test-runtime\n",
		"codex-test-runtime": "#!/bin/sh\nprintf 'started'\n",
	} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	out, err := Command(t.Context(), "--version").CombinedOutput()
	if err != nil || string(out) != "started" {
		t.Fatalf("launch: %s, %v", out, err)
	}
	if got := find([]string{d}); got != bin {
		t.Fatalf("fallback = %q", got)
	}
}

func TestInvalidOverrideCannotLaunchFallback(t *testing.T) {
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(t.TempDir(), "missing"))
	err := Command(t.Context()).Run()
	if err == nil || !strings.Contains(err.Error(), "npm install -g @openai/codex") {
		t.Fatalf("error = %v", err)
	}
}

func TestFallbackSkipsNonExecutables(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "codex"), []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := find([]string{d}); got != "" {
		t.Fatalf("resolved %q", got)
	}
}

func TestEnvAtReplacesInheritedCodexHomeWithoutMutatingParent(t *testing.T) {
	t.Setenv("CODEX_HOME", "/tmp/inherited-codex-home")
	want := filepath.Join(t.TempDir(), "second")
	env := EnvAt("/usr/bin/true", want)
	var homes []string
	for _, kv := range env {
		if strings.HasPrefix(kv, "CODEX_HOME=") {
			homes = append(homes, strings.TrimPrefix(kv, "CODEX_HOME="))
		}
	}
	if len(homes) != 1 || homes[0] != want {
		t.Fatalf("CODEX_HOME entries=%q", homes)
	}
	if got := os.Getenv("CODEX_HOME"); got != "/tmp/inherited-codex-home" {
		t.Fatalf("parent environment mutated: %q", got)
	}
}
