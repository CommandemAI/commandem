//go:build darwin || linux

package agentaccount

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveInspectionSharesPolicyWithoutWrites(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	dir := filepath.Join(root, "agent-accounts", "claude")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "accounts.json")
	raw := []byte(`{"profiles":[{"name":"Work","home":"/synthetic-profile"}]}`)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	p, e := ResolveInspection("claude", "work")
	if e != nil || p.Name != "Work" || p.Home != "/synthetic-profile" {
		t.Fatal(e)
	}
	ordinary, e := Resolve("claude", "work")
	if e != nil || ordinary != p {
		t.Fatal("policy differs", e)
	}
	after, e := os.ReadFile(path)
	if e != nil || string(after) != string(raw) {
		t.Fatal("registry rewritten")
	}
}
func TestResolveInspectionRefusesUnsafeRegistry(t *testing.T) {
	for _, arm := range []string{"overflow", "directory", "symlink", "duplicate", "unicode_alias", "malformed", "invalid_profile"} {
		t.Run(arm, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("COMMANDEM_HOME", root)
			t.Setenv("POLARIS_HOME", "")
			dir := filepath.Join(root, "agent-accounts", "claude")
			if e := os.MkdirAll(dir, 0700); e != nil {
				t.Fatal(e)
			}
			path := filepath.Join(dir, "accounts.json")
			raw := `{"profiles":[]}`
			switch arm {
			case "overflow":
				raw = strings.Repeat(" ", inspectionRegistryLimit+1)
			case "directory":
				if e := os.Mkdir(path, 0700); e != nil {
					t.Fatal(e)
				}
			case "symlink":
				target := filepath.Join(root, "target")
				if e := os.WriteFile(target, []byte(raw), 0600); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(target, path); e != nil {
					t.Fatal(e)
				}
			case "duplicate":
				raw = `{"profiles":[],"profiles":[]}`
			case "unicode_alias":
				raw = `{"profiles":[],"profileſ":[]}`
			case "malformed":
				raw = `{`
			case "invalid_profile":
				raw = `{"profiles":[{"name":"default","home":"/bad"}]}`
			}
			if arm != "directory" && arm != "symlink" {
				if e := os.WriteFile(path, []byte(raw), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := ResolveInspection("claude", "default"); e == nil {
				t.Fatal("unsafe registry admitted")
			}
		})
	}
}
func TestResolveInspectionLegacyHomeDoesNotMigrate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS legacy migration contract")
	}
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	legacy := filepath.Join(root, "Library", "Application Support", "polaris")
	dir := filepath.Join(legacy, "agent-accounts", "claude")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	raw := []byte(`{"profiles":[{"name":"Work","home":"/synthetic-profile"}]}`)
	if e := os.WriteFile(filepath.Join(dir, "accounts.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := ResolveInspection("claude", "Work"); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(legacy); e != nil {
		t.Fatal("legacy moved")
	}
	if _, e := os.Stat(filepath.Join(root, "Library", "Application Support", "commandem")); !os.IsNotExist(e) {
		t.Fatal("new support directory created")
	}
}
