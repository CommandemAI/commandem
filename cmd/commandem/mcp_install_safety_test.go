package main

import (
	"os"
	"path/filepath"
	"testing"
)

func desktopCfgPath(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Library", "Application Support", "Claude")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "claude_desktop_config.json")
}

// A 0600 config (it may hold other servers' API keys) must stay 0600 across
// install and uninstall; the atomic rename used to widen it to 0644.
func TestMCPInstallDesktopPreservesMode(t *testing.T) {
	cfg := desktopCfgPath(t)
	if err := os.WriteFile(cfg, []byte(`{"mcpServers":{"other":{"command":"x","env":{"K":"v"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, remove := range []bool{false, true} {
		if code := mcpInstallDesktop(remove); code != 0 {
			t.Fatalf("install(remove=%v) exit %d", remove, code)
		}
		fi, err := os.Stat(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Errorf("remove=%v: mode widened to %o, want 600", remove, got)
		}
	}
}

// A fresh config is created private, not world-readable.
func TestMCPInstallDesktopFreshFileIsPrivate(t *testing.T) {
	cfg := desktopCfgPath(t)
	if code := mcpInstallDesktop(false); code != 0 {
		t.Fatalf("install exit %d", code)
	}
	fi, err := os.Stat(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got&0o077 != 0 {
		t.Errorf("fresh config mode %o is readable by others", got)
	}
}

// A symlinked config (dotfiles) is written THROUGH: the link survives and
// the link target receives the update.
func TestMCPInstallDesktopWritesThroughSymlink(t *testing.T) {
	cfg := desktopCfgPath(t)
	real := filepath.Join(t.TempDir(), "dotfiles-claude.json")
	if err := os.WriteFile(real, []byte(`{"globalShortcut":"Cmd+X"}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, cfg); err != nil {
		t.Fatal(err)
	}
	if code := mcpInstallDesktop(false); code != 0 {
		t.Fatalf("install exit %d", code)
	}
	fi, err := os.Lstat(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the symlink was replaced by a regular file")
	}
	root := readDesktopCfg(t, real)
	if _, ok := root["mcpServers"].(map[string]any)["commandem"]; !ok {
		t.Error("the link target did not receive the commandem server")
	}
	if root["globalShortcut"] != "Cmd+X" {
		t.Error("the link target lost an existing key")
	}
	if tfi, _ := os.Stat(real); tfi.Mode().Perm() != 0o640 {
		t.Errorf("link target mode changed to %o", tfi.Mode().Perm())
	}
}

// A non-object mcpServers is refused, never silently replaced.
func TestMCPInstallDesktopRefusesNonObjectServers(t *testing.T) {
	cfg := desktopCfgPath(t)
	seed := `{"mcpServers":["keep-me"]}`
	if err := os.WriteFile(cfg, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := mcpInstallDesktop(false); code == 0 {
		t.Fatal("install accepted a non-object mcpServers")
	}
	if b, _ := os.ReadFile(cfg); string(b) != seed {
		t.Errorf("config was modified: %s", b)
	}
}
