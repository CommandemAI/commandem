// Package screenshot resolves the macOS screenshot save location and
// recognizes screenshot files, so commandem can detect a freshly-taken
// screenshot and offer to analyze it. macOS-only (it shells `defaults`);
// on other platforms Location falls back to ~/Desktop and the matcher
// still works by name.
package screenshot

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Location returns the directory macOS saves screenshots to. It reads
// `defaults read com.apple.screencapture location` (the user-configured
// dir), expands a leading ~, and falls back to ~/Desktop (the macOS
// default) when the pref is unset or unreadable.
func Location() string {
	out, err := exec.Command("defaults", "read", "com.apple.screencapture", "location").Output()
	loc := strings.TrimSpace(string(out))
	if err != nil || loc == "" {
		return defaultDir("Desktop")
	}
	return expandTilde(loc)
}

// NamePrefix returns the configured screenshot filename prefix
// (`defaults read com.apple.screencapture name`), defaulting to
// "Screenshot" (the macOS default).
func NamePrefix() string {
	out, err := exec.Command("defaults", "read", "com.apple.screencapture", "name").Output()
	name := strings.TrimSpace(string(out))
	if err != nil || name == "" {
		return "Screenshot"
	}
	return name
}

// IsScreenshot reports whether a filename looks like a screenshot: an image
// extension plus a name that starts with the configured prefix or contains
// the macOS "Screenshot"/"Screen Shot" markers (case-insensitive). prefix
// is the configured NamePrefix (pass it in so callers read the pref once).
func IsScreenshot(name, prefix string) bool {
	lower := strings.ToLower(name)
	if !hasImageExt(lower) {
		return false
	}
	if prefix != "" && strings.HasPrefix(lower, strings.ToLower(prefix)) {
		return true
	}
	return strings.Contains(lower, "screenshot") || strings.Contains(lower, "screen shot")
}

// Shot is one screenshot file with its modification time.
type Shot struct {
	Path    string
	ModTime int64 // unix seconds
}

// Recent returns up to n most-recently-modified screenshot files in dir,
// newest first. A missing/unreadable dir yields an empty slice, no error
// (the caller just has nothing to show).
func Recent(dir string, n int) []Shot {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	prefix := NamePrefix()
	var shots []Shot
	for _, e := range entries {
		if e.IsDir() || !IsScreenshot(e.Name(), prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		shots = append(shots, Shot{
			Path:    filepath.Join(dir, e.Name()),
			ModTime: info.ModTime().Unix(),
		})
	}
	sort.Slice(shots, func(i, j int) bool { return shots[i].ModTime > shots[j].ModTime })
	if n > 0 && len(shots) > n {
		shots = shots[:n]
	}
	return shots
}

func hasImageExt(lower string) bool {
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".heic", ".tiff", ".gif"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func expandTilde(p string) string {
	if p == "~" {
		return defaultDir("")
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func defaultDir(sub string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return sub
	}
	if sub == "" {
		return home
	}
	return filepath.Join(home, sub)
}
