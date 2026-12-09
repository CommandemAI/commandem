package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// toolchainCacheSpecs name each private cache: its environment key and its
// directory below the per-chat base.
var toolchainCacheSpecs = []struct{ key, leaf string }{
	{"GOCACHE", "go-build"},
	{"GOMODCACHE", "go-mod"},
	{"npm_config_cache", "npm"},
	{"CARGO_HOME", "cargo"},
	{"PIP_CACHE_DIR", "pip"},
	{"XDG_CACHE_HOME", "xdg"},
}

// ToolchainCaches is a set of private per-chat cache directories: the
// environment to hand the engine and the roots the floor makes writable.
type ToolchainCaches struct {
	Env   []string // KEY=value
	Roots []string // canonical writable directories
}

// EnvValue returns the value set for key, or "".
func (c ToolchainCaches) EnvValue(key string) string {
	for _, kv := range c.Env {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			return v
		}
	}
	return ""
}

// PrivateToolchainCaches creates one private cache directory per toolchain
// below base (the chat's own directory) so a confined chat never writes the
// owner's shared caches. A cache the environment already names must sit below
// base; anything else is refused rather than silently redirected, because a
// shared cache lets one chat plant code another build runs. Directories are
// created 0700 and a symlink in place of a cache directory is refused.
func PrivateToolchainCaches(base string, getenv func(string) string) (ToolchainCaches, error) {
	if !filepath.IsAbs(base) {
		return ToolchainCaches{}, fmt.Errorf("cache base %q must be absolute", base)
	}
	base = filepath.Clean(base)
	var c ToolchainCaches
	for _, spec := range toolchainCacheSpecs {
		path := ""
		if getenv != nil {
			path = getenv(spec.key)
		}
		if path == "" {
			path = filepath.Join(base, spec.leaf)
		}
		path = filepath.Clean(path)
		rel, err := filepath.Rel(base, path)
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			return ToolchainCaches{}, fmt.Errorf("%s must name a cache directory below %s", spec.key, base)
		}
		if err := ensurePrivateDir(base, path); err != nil {
			return ToolchainCaches{}, fmt.Errorf("%s: %w", spec.key, err)
		}
		c.Env = append(c.Env, spec.key+"="+path)
		c.Roots = append(c.Roots, path)
	}
	return c, nil
}

// ensurePrivateDir creates path (and parents below base) as 0700 directories,
// refusing any symlink or non-directory along the way below base.
func ensurePrivateDir(base, path string) error {
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	rel, _ := filepath.Rel(base, path)
	cur := base
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		switch {
		case os.IsNotExist(err):
			if err := os.Mkdir(cur, 0o700); err != nil {
				return err
			}
		case err != nil:
			return err
		case st.Mode()&os.ModeSymlink != 0 || !st.IsDir():
			return fmt.Errorf("%s is not a plain directory", cur)
		}
	}
	return nil
}

// StateAllowlist is the engine state the floor opens for writing, and the
// engine configuration it keeps write-denied.
type StateAllowlist struct {
	Writable  []string // directories
	Files     []string // exact files (history, sqlite and its -wal/-shm)
	Protected []string // write-denied paths
}

// CodexStateAllowlist returns the Codex state a confined chat may write
// (sessions, logs, history, sqlite databases) and the paths it may not
// (skills, plugins, memories, rules, hooks, config, instructions, and the
// workspace's own .codex). Only existing files are listed by name; the
// credential file auth.json is never writable.
func CodexStateAllowlist(codexHome, workspace string) StateAllowlist {
	var a StateAllowlist
	for _, d := range []string{"sessions", "log", "logs"} {
		a.Writable = append(a.Writable, filepath.Join(codexHome, d))
	}
	a.Files = append(a.Files, filepath.Join(codexHome, "history.jsonl"))
	if entries, err := os.ReadDir(codexHome); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			n := e.Name()
			if strings.Contains(n, ".sqlite") || strings.HasSuffix(n, ".db") || strings.Contains(n, ".db-") {
				a.Files = append(a.Files, filepath.Join(codexHome, n))
			}
		}
	}
	for _, p := range []string{"skills", "plugins", "memories", "rules", "hooks", "config.toml", "AGENTS.md"} {
		a.Protected = append(a.Protected, filepath.Join(codexHome, p))
	}
	if workspace != "" {
		a.Protected = append(a.Protected, filepath.Join(workspace, ".codex"))
	}
	sort.Strings(a.Writable)
	sort.Strings(a.Files)
	sort.Strings(a.Protected)
	return a
}
