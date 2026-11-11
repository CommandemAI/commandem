// Package grokbin resolves the native Grok Build executable without running it.
package grokbin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const NotFoundMsg = "Grok Build executable not found; set COMMANDEM_GROK_BIN to an absolute executable path"

func executable(path string) bool {
	info, err := os.Stat(path)
	return filepath.IsAbs(path) && err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0
}

// fallbackDirs are the absolute install locations probed when PATH has no
// grok (a GUI-launched process often lacks Homebrew on PATH).
// COMMANDEM_GROK_FALLBACK_DIRS, when set (even empty), replaces them with a
// path-list so a hermetic test or an operator can exclude the system dirs.
func fallbackDirs() []string {
	if v, ok := os.LookupEnv("COMMANDEM_GROK_FALLBACK_DIRS"); ok {
		var dirs []string
		for _, d := range filepath.SplitList(v) {
			if d != "" {
				dirs = append(dirs, d)
			}
		}
		return dirs
	}
	return []string{"/opt/homebrew/bin", "/usr/local/bin"}
}

// Path never invokes discovery commands. An invalid explicit override refuses
// instead of falling back to a different installation.
func Path() string {
	if p := os.Getenv("COMMANDEM_GROK_BIN"); p != "" {
		if executable(p) {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath("grok"); err == nil && executable(p) {
		return p
	}
	for _, dir := range fallbackDirs() {
		p := filepath.Join(dir, "grok")
		if executable(p) {
			return p
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", "grok")
		if executable(p) {
			return p
		}
	}
	return ""
}

// EnvAt selects a provider-owned state root and isolates ordinary HOME/XDG/TMP
// paths below it. It intentionally inherits no credentials, proxy settings,
// auth helpers, endpoint overrides or foreign harness configuration. Native
// cached authentication inside the explicitly selected GROK_HOME may still
// apply automatically. Existing state directories must already be private;
// their permissions are never changed.
// This checks directory mode bits, not ancestor ownership or ACLs, and is not a
// filesystem/network sandbox.
func EnvAt(bin, stateRoot string) ([]string, error) {
	if !executable(bin) {
		return nil, fmt.Errorf("Grok Build requires an absolute executable binary")
	}
	if !filepath.IsAbs(stateRoot) || filepath.Clean(stateRoot) == string(filepath.Separator) {
		return nil, fmt.Errorf("Grok Build requires an explicit absolute provider state directory")
	}
	childRoot := filepath.Join(stateRoot, "commandem")
	home := filepath.Join(childRoot, "home")
	tmp := filepath.Join(childRoot, "tmp")
	for _, dir := range []string{stateRoot, childRoot, home, tmp, filepath.Join(home, ".config"), filepath.Join(home, ".cache"), filepath.Join(home, ".local"), filepath.Join(home, ".local", "share")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("Grok Build state directory unavailable")
		}
		info, err := os.Lstat(dir)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, fmt.Errorf("Grok Build state directory %s must be a real directory, not a symlink or file", dir)
		}
		if info.Mode().Perm()&0077 != 0 {
			// Commandem never changes the mode itself; the owner decides.
			return nil, fmt.Errorf("Grok Build state directory %s is readable by other users (it holds your sign-in and session transcripts); run: chmod 700 %s", dir, dir)
		}
	}
	env := []string{"HOME=" + home, "GROK_HOME=" + stateRoot, "TMPDIR=" + tmp, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_CACHE_HOME=" + filepath.Join(home, ".cache"), "XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"), "PATH=" + strings.Join([]string{filepath.Dir(bin), "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, string(os.PathListSeparator)), "GROK_DISABLE_AUTOUPDATER=1"}
	for _, vendor := range []string{"CLAUDE", "CURSOR"} {
		for _, kind := range []string{"AGENTS", "HOOKS", "MCPS", "RULES", "SKILLS"} {
			env = append(env, "GROK_"+vendor+"_"+kind+"_ENABLED=false")
		}
	}
	return env, nil
}
