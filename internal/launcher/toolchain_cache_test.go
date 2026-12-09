package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateToolchainCachesDefaultsBelowBase(t *testing.T) {
	base := t.TempDir()
	c, err := PrivateToolchainCaches(base, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"GOCACHE", "GOMODCACHE", "npm_config_cache", "CARGO_HOME", "PIP_CACHE_DIR", "XDG_CACHE_HOME"} {
		v := c.EnvValue(key)
		if v == "" || !strings.HasPrefix(v, base+string(filepath.Separator)) {
			t.Errorf("%s = %q, want below %s", key, v, base)
		}
		if !contains(c.Roots, v) {
			t.Errorf("%s not in writable roots", key)
		}
		st, err := os.Stat(v)
		if err != nil || st.Mode().Perm() != 0o700 {
			t.Errorf("%s not a 0700 directory: %v %v", v, st, err)
		}
	}
}

func TestPrivateToolchainCachesRefuseSharedOverride(t *testing.T) {
	base := t.TempDir()
	shared := filepath.Join(t.TempDir(), "shared-go-cache")
	_, err := PrivateToolchainCaches(base, func(k string) string {
		if k == "GOCACHE" {
			return shared
		}
		return ""
	})
	if err == nil {
		t.Fatal("an override outside the base must be refused")
	}
}

func TestPrivateToolchainCachesAcceptOverrideInside(t *testing.T) {
	base := t.TempDir()
	want := filepath.Join(base, "mine", "go")
	c, err := PrivateToolchainCaches(base, func(k string) string {
		if k == "GOCACHE" {
			return want
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.EnvValue("GOCACHE") != want {
		t.Fatalf("got %q", c.EnvValue("GOCACHE"))
	}
}

func TestPrivateToolchainCachesRefuseSymlinkRedirect(t *testing.T) {
	base := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(base, "go-build")); err != nil {
		t.Fatal(err)
	}
	if _, err := PrivateToolchainCaches(base, noEnv); err == nil {
		t.Fatal("a symlinked cache directory must be refused")
	}
}

func TestPrivateToolchainCachesRefuseRelativeBase(t *testing.T) {
	if _, err := PrivateToolchainCaches("rel", noEnv); err == nil {
		t.Fatal("relative base must be refused")
	}
}

func TestCodexStateAllowlist(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"sessions", "log", "skills", "plugins", "memories", "rules", "hooks"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"history.jsonl", "state_5.sqlite", "state_5.sqlite-wal", "state_5.sqlite-shm", "config.toml", "AGENTS.md", "auth.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(home, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ws := t.TempDir()
	a := CodexStateAllowlist(home, ws)
	for _, d := range []string{"sessions", "log"} {
		if !contains(a.Writable, filepath.Join(home, d)) {
			t.Errorf("%s must be writable: %v", d, a.Writable)
		}
	}
	for _, f := range []string{"history.jsonl", "state_5.sqlite", "state_5.sqlite-wal", "state_5.sqlite-shm"} {
		if !contains(a.Files, filepath.Join(home, f)) {
			t.Errorf("%s must be a writable file: %v", f, a.Files)
		}
	}
	for _, p := range []string{"skills", "plugins", "memories", "rules", "hooks", "config.toml", "AGENTS.md"} {
		if !contains(a.Protected, filepath.Join(home, p)) {
			t.Errorf("%s must be protected: %v", p, a.Protected)
		}
		if contains(a.Writable, filepath.Join(home, p)) || contains(a.Files, filepath.Join(home, p)) {
			t.Errorf("%s must not be writable", p)
		}
	}
	if !contains(a.Protected, filepath.Join(ws, ".codex")) {
		t.Errorf("workspace .codex must be protected: %v", a.Protected)
	}
	for _, f := range []string{"auth.json", "notes.txt"} {
		if contains(a.Files, filepath.Join(home, f)) || contains(a.Writable, filepath.Join(home, f)) {
			t.Errorf("%s must not be writable", f)
		}
	}
}

func TestCodexStateAllowlistEmptyWorkspaceAddsNoRelativePath(t *testing.T) {
	a := CodexStateAllowlist(t.TempDir(), "")
	for _, p := range a.Protected {
		if !filepath.IsAbs(p) {
			t.Errorf("relative protected path %q", p)
		}
	}
}
