package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

func canonicalWritableRoot(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.TrimSpace(path) != path ||
		strings.ContainsAny(path, "*?[") || strings.ContainsFunc(path, unicode.IsControl) {
		return "", errors.New("expected a literal absolute directory")
	}
	clean := filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", err
	}
	expected := clean
	if runtime.GOOS == "darwin" && (pathWithin("/tmp", clean) || pathWithin("/var", clean)) {
		expected = "/private" + clean
	}
	if resolved != clean && resolved != expected {
		return "", errors.New("the approved directory is redirected")
	}
	if unsafeWritableRoot(resolved) {
		return "", errors.New("the directory is too broad or reserved")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("the approved path is not a directory")
	}
	return resolved, nil
}

func unsafeWritableRoot(path string) bool {
	if runtime.GOOS == "darwin" {
		path = strings.ToLower(path)
	}
	if filepath.Dir(path) == path || path == "/volumes" || filepath.Dir(path) == "/volumes" {
		return true
	}
	home, err := os.UserHomeDir()
	if err == nil {
		physicalHome, resolveErr := filepath.EvalSymlinks(home)
		if resolveErr == nil {
			home = physicalHome
		}
		keychains := filepath.Join(home, "Library", "Keychains")
		if runtime.GOOS == "darwin" {
			home, keychains = strings.ToLower(home), strings.ToLower(keychains)
		}
		if pathWithin(path, home) || pathWithin(path, keychains) || pathWithin(keychains, path) {
			return true
		}
	}
	// Paths under a permitted application-data directory remain usable.
	// These special directories have separate system/sandbox semantics.
	for _, broad := range []string{"/tmp", "/private", "/private/tmp", "/var", "/private/var", "/var/tmp", "/private/var/tmp"} {
		if path == broad {
			return true
		}
	}
	for _, reserved := range []string{"/system", "/usr", "/etc", "/private/etc", "/dev", "/proc", "/sys", "/library/keychains"} {
		if pathWithin(reserved, path) || pathWithin(path, reserved) {
			return true
		}
	}
	return false
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
