package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReconcileTierHookPreservesOtherSettingsAndIsIdempotent(t *testing.T) {
	raw := []byte(`{"model":"opus","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"other-hook"}]}]}}`)
	command := `'/Applications/Commandem App/commandem' ` + tierHookMarker
	next, report, err := reconcileTierHook(raw, command, true)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Installed || report.Command != command {
		t.Fatalf("report = %+v", report)
	}
	var cfg map[string]any
	if err := json.Unmarshal(next, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["model"] != "opus" || !strings.Contains(string(next), "other-hook") {
		t.Fatalf("unrelated settings lost: %s", next)
	}
	again, _, err := reconcileTierHook(next, command, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(again), tierHookMarker) != 1 {
		t.Fatalf("install duplicated hook: %s", again)
	}
}

func TestReconcileTierHookUninstallPreservesOtherHooks(t *testing.T) {
	command := "/usr/local/bin/commandem " + tierHookMarker
	installed, _, err := reconcileTierHook([]byte(`{"hooks":{"PreToolUse":[{"hooks":[{"command":"other-hook"}]}]}}`), command, true)
	if err != nil {
		t.Fatal(err)
	}
	next, report, err := reconcileTierHook(installed, command, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Installed || strings.Contains(string(next), tierHookMarker) || !strings.Contains(string(next), "other-hook") {
		t.Fatalf("uninstall result: report=%+v json=%s", report, next)
	}
}

func TestReconcileTierHookRefusesMalformedSettings(t *testing.T) {
	if _, _, err := reconcileTierHook([]byte(`{"hooks":`), "command", true); err == nil {
		t.Fatal("malformed user settings must not be overwritten")
	}
}

func TestInspectTierHook(t *testing.T) {
	command := "/bin/commandem " + tierHookMarker
	raw, _, err := reconcileTierHook(nil, command, true)
	if err != nil {
		t.Fatal(err)
	}
	installed, got, err := inspectTierHook(raw)
	if err != nil || !installed || got != command {
		t.Fatalf("inspect = %v %q %v", installed, got, err)
	}
}

func TestHooksVerbInstallStatusUninstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if code, _ := execVerb(t, "hooks", "--install"); code != 0 {
		t.Fatalf("install exit = %d", code)
	}
	path := filepath.Join(dir, "settings.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	installed, _, err := inspectTierHook(raw)
	if err != nil || !installed {
		t.Fatalf("installed = %v, err = %v", installed, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("settings mode = %v, want 0600", info.Mode().Perm())
	}
	if code, _ := execVerb(t, "hooks", "--status", "--json"); code != 0 {
		t.Fatalf("status exit = %d", code)
	}
	if code, _ := execVerb(t, "hooks", "--uninstall"); code != 0 {
		t.Fatalf("uninstall exit = %d", code)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	installed, _, err = inspectTierHook(raw)
	if err != nil || installed {
		t.Fatalf("installed after uninstall = %v, err = %v", installed, err)
	}
}
