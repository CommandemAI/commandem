// Package musebin resolves the native Meta Muse executable without running it.
package musebin

import (
	"os"
	"os/exec"
	"path/filepath"
)

// NotFoundMsg is static and secret-free, so callers may pass it through.
const NotFoundMsg = "Meta Muse executable not found; set COMMANDEM_MUSE_BIN to an absolute executable path"

func executable(path string) bool {
	info, err := os.Stat(path)
	return filepath.IsAbs(path) && err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0
}

// fallbackDirs are probed when PATH has no muse (a GUI-launched process often
// lacks ~/.local/bin). COMMANDEM_MUSE_FALLBACK_DIRS, when set (even empty),
// replaces them so a hermetic test can exclude real install locations.
func fallbackDirs() []string {
	if v, ok := os.LookupEnv("COMMANDEM_MUSE_FALLBACK_DIRS"); ok {
		var dirs []string
		for _, d := range filepath.SplitList(v) {
			if d != "" {
				dirs = append(dirs, d)
			}
		}
		return dirs
	}
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}

// Path never invokes discovery commands. An invalid explicit override refuses
// instead of falling back to a different installation.
func Path() string {
	if p := os.Getenv("COMMANDEM_MUSE_BIN"); p != "" {
		if executable(p) {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath("muse"); err == nil && executable(p) {
		return p
	}
	for _, dir := range fallbackDirs() {
		if p := filepath.Join(dir, "muse"); executable(p) {
			return p
		}
	}
	return ""
}
