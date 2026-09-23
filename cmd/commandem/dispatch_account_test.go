package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func TestResolveDispatchAccountRefusesUnknownBeforeSpawn(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := resolveDispatchAccount("codex", "missing"); err == nil {
		t.Fatal("unknown account accepted")
	}
}

func TestAutopilotUnknownAccountRefusedBeforeProviderSpawn(t *testing.T) {
	roleFixture(t, "")
	marker := filepath.Join(t.TempDir(), "spawned")
	provider := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(provider, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", provider)

	code, out := execVerb(t, "autopilot", "--agent", "codex", "--account", "missing", "--yes", "role-fixture", "inspect")
	if code != 2 || !strings.Contains(out, "account") {
		t.Fatalf("exit %d output %q, want account refusal", code, out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("provider spawned before account validation: stat error %v", err)
	}
}

func TestResolveDispatchAccountReturnsNamedRuntimeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	profile, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveDispatchAccount("codex", "WORK")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "work" || filepath.Clean(got.Home) != filepath.Clean(profile.Home) {
		t.Fatalf("resolved = %+v, want work at %s", got, profile.Home)
	}
}

func TestResolveDispatchAccountRejectsNamedProfileForUnsupportedAgent(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if got, err := resolveDispatchAccount("local", "default"); err != nil || got != (dispatchAccount{}) {
		t.Fatalf("local default = %+v, %v", got, err)
	}
	if _, err := resolveDispatchAccount("local", "work"); err == nil {
		t.Fatal("named local account accepted")
	}
}
