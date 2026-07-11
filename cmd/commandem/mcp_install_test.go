package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func readDesktopCfg(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	return root
}

// TestMCPInstallDesktopMergesAndPreserves is the load-bearing test: installing
// must add the commandem server without disturbing the user's other keys, be
// idempotent, and uninstall only its own entry.
func TestMCPInstallDesktopMergesAndPreserves(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, "Library", "Application Support", "Claude")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(cfgDir, "claude_desktop_config.json")
	seed := `{"globalShortcut":"Cmd+X","mcpServers":{"other":{"command":"x"}}}`
	if err := os.WriteFile(cfg, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := mcpInstallDesktop(false); code != 0 {
		t.Fatalf("install exit %d", code)
	}
	root := readDesktopCfg(t, cfg)
	servers := root["mcpServers"].(map[string]any)
	if _, ok := servers["commandem"]; !ok {
		t.Error("commandem server not added")
	}
	if _, ok := servers["other"]; !ok {
		t.Error("existing 'other' server was clobbered")
	}
	if root["globalShortcut"] != "Cmd+X" {
		t.Errorf("top-level key lost: globalShortcut = %v", root["globalShortcut"])
	}

	// Idempotent: a second install is a clean no-op-shaped success.
	if code := mcpInstallDesktop(false); code != 0 {
		t.Fatalf("second install exit %d", code)
	}

	// Uninstall drops only commandem.
	if code := mcpInstallDesktop(true); code != 0 {
		t.Fatalf("uninstall exit %d", code)
	}
	root = readDesktopCfg(t, cfg)
	servers = root["mcpServers"].(map[string]any)
	if _, ok := servers["commandem"]; ok {
		t.Error("commandem not removed on uninstall")
	}
	if _, ok := servers["other"]; !ok {
		t.Error("uninstall dropped the 'other' server too")
	}
}

// TestMCPInstallDesktopFreshFile installs when Claude Desktop has never written
// a config (the dir/file don't exist yet).
func TestMCPInstallDesktopFreshFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if code := mcpInstallDesktop(false); code != 0 {
		t.Fatalf("fresh install exit %d", code)
	}
	cfg := filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	root := readDesktopCfg(t, cfg)
	if _, ok := root["mcpServers"].(map[string]any)["commandem"]; !ok {
		t.Error("commandem missing after fresh install")
	}
}

// TestMCPInstallDesktopRefusesCorrupt must never clobber an unparseable config.
func TestMCPInstallDesktopRefusesCorrupt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, "Library", "Application Support", "Claude")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(cfgDir, "claude_desktop_config.json")
	if err := os.WriteFile(cfg, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := mcpInstallDesktop(false); code == 0 {
		t.Error("expected non-zero exit on a corrupt config")
	}
	if b, _ := os.ReadFile(cfg); string(b) != "{not json" {
		t.Errorf("corrupt config was modified: %s", b)
	}
}
