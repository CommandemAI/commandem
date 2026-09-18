package geminibin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMinimalPATHLaunch(t *testing.T) {
	d := t.TempDir()
	bin := filepath.Join(d, "gemini")
	// env must find a sibling interpreter even when the parent cannot.
	for name, body := range map[string]string{
		"gemini":              "#!/usr/bin/env gemini-test-runtime\n",
		"gemini-test-runtime": "#!/bin/sh\nprintf 'started'\n",
	} {
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)
	out, err := Command(t.Context(), "--version").CombinedOutput()
	if err != nil || string(out) != "started" {
		t.Fatalf("launch: %s, %v", out, err)
	}
	if got := find([]string{d}); got != bin {
		t.Fatalf("fallback = %q", got)
	}
}

func TestInvalidOverrideCannotLaunchFallback(t *testing.T) {
	t.Setenv("COMMANDEM_GEMINI_BIN", filepath.Join(t.TempDir(), "missing"))
	err := Command(t.Context()).Run()
	if err == nil || !strings.Contains(err.Error(), "npm install -g @google/gemini-cli") {
		t.Fatalf("error = %v", err)
	}
}

func TestFallbackSkipsNonExecutables(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "gemini"), []byte("not executable"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := find([]string{d}); got != "" {
		t.Fatalf("resolved %q", got)
	}
}

func TestEnvAtReplacesProfileWithoutMutatingParent(t *testing.T) {
	t.Setenv("GEMINI_CLI_HOME", "/inherited")
	env := EnvAt("/bin/gemini", "/isolated")
	if os.Getenv("GEMINI_CLI_HOME") != "/inherited" {
		t.Fatal("parent environment mutated")
	}
	found := false
	for _, kv := range env {
		if kv == "GEMINI_CLI_HOME=/inherited" {
			t.Fatal("inherited profile leaked")
		}
		if kv == "GEMINI_CLI_HOME=/isolated" {
			found = true
		}
	}
	if !found {
		t.Fatal("isolated profile missing")
	}
}
