package support

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// StateSyncEntries is shared by setup and atomic writers: only these state
// files/directories are owner-configured for sync; credentials remain local.
func StateSyncEntries() []string {
	return []string{"state.json", "settings.toml", "preferences.json", "notes/", "history.jsonl", "agents.json", "policy.toml"}
}

func StateSyncDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs", "polaris-state")
}

// AtomicStateWritePath preserves only the exact final-component links installed
// by sync-state setup. Other symlinks retain the caller's existing replacement
// semantics; this is not general permission to follow arbitrary write targets.
func AtomicStateWritePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(Dir())
	if err != nil {
		return "", err
	}
	if filepath.Dir(abs) != root {
		return path, nil
	}
	name := filepath.Base(abs)
	allowed := false
	for _, entry := range StateSyncEntries() {
		if !strings.HasSuffix(entry, "/") && entry == name {
			allowed = true
			break
		}
	}
	if !allowed {
		return path, nil
	}
	shared := StateSyncDir()
	if shared == "" {
		return path, nil
	}
	expected := filepath.Join(shared, name)
	link, err := os.Readlink(path)
	if err != nil || link != expected {
		return path, nil
	}
	if fi, err := os.Lstat(expected); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("synced state target %s is itself a symlink; refusing atomic write", expected)
	} else if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect synced state target %s: %w", expected, err)
	}
	return expected, nil
}
