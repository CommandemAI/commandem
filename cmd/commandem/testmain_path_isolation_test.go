package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScrubInheritedStashguardPATHUsesOnlySuppliedRoots(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	override := filepath.Join(root, "state")
	xdg := filepath.Join(root, "xdg")
	local := filepath.Join(root, "local")
	for _, tc := range []struct {
		name string
		goos string
		env  map[string]string
		base string
	}{
		{"darwin-current", "darwin", map[string]string{"HOME": home}, filepath.Join(home, "Library", "Application Support", "commandem")},
		{"darwin-legacy", "darwin", map[string]string{"HOME": home}, filepath.Join(home, "Library", "Application Support", "polaris")},
		{"commandem-home", "darwin", map[string]string{"COMMANDEM_HOME": override}, override},
		{"legacy-home", "darwin", map[string]string{"POLARIS_HOME": override}, override},
		{"commandem-support", "darwin", map[string]string{"COMMANDEM_SUPPORT_DIR": override}, override},
		{"legacy-support", "darwin", map[string]string{"POLARIS_SUPPORT_DIR": override}, override},
		{"commandem-support-tilde", "darwin", map[string]string{"HOME": home, "COMMANDEM_SUPPORT_DIR": "~/state"}, filepath.Join(home, "state")},
		{"legacy-support-tilde", "darwin", map[string]string{"HOME": home, "POLARIS_SUPPORT_DIR": "~/state"}, filepath.Join(home, "state")},
		{"support-home-only", "darwin", map[string]string{"HOME": home, "COMMANDEM_SUPPORT_DIR": "~"}, home},
		{"windows-support-tilde", "windows", map[string]string{"HOME": filepath.Join(root, "unrelated-home"), "USERPROFILE": home, "COMMANDEM_SUPPORT_DIR": "~/state"}, filepath.Join(home, "state")},
		{"windows-support-native-tilde", "windows", map[string]string{"USERPROFILE": home, "POLARIS_SUPPORT_DIR": `~\state`}, filepath.Join(home, "state")},
		{"linux-xdg", "linux", map[string]string{"HOME": home, "XDG_DATA_HOME": xdg}, filepath.Join(xdg, "commandem")},
		{"linux-home", "linux", map[string]string{"HOME": home}, filepath.Join(home, ".local", "share", "commandem")},
		{"windows-local", "windows", map[string]string{"USERPROFILE": home, "LOCALAPPDATA": local}, filepath.Join(local, "commandem")},
		{"windows-home", "windows", map[string]string{"USERPROFILE": home}, filepath.Join(home, ".local", "share", "commandem")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shim := filepath.Join(tc.base, "stashguard", "bin")
			unrelated := filepath.Join(root, "unrelated", "stashguard", "bin")
			tools := filepath.Join(root, "tools")
			path := strings.Join([]string{shim, unrelated, tools, shim}, string(os.PathListSeparator))
			got := scrubInheritedTestStashguardPATH(path, tc.goos, func(key string) string { return tc.env[key] })
			want := strings.Join([]string{unrelated, tools}, string(os.PathListSeparator))
			if got != want {
				t.Fatalf("inherited shim scrub = %q, want %q", got, want)
			}
		})
	}
}

func TestScrubInheritedStashguardPATHDoesNotMigrateLegacyState(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, "polaris")
	current := filepath.Join(base, "commandem")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(legacy, "sentinel")
	want := []byte("synthetic legacy state stays in place\n")
	if err := os.WriteFile(sentinel, want, 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		if key == "HOME" {
			return home
		}
		return ""
	}
	path := strings.Join([]string{filepath.Join(current, "stashguard", "bin"), filepath.Join(legacy, "stashguard", "bin")}, string(os.PathListSeparator))
	if got := scrubInheritedTestStashguardPATH(path, "darwin", getenv); got != "" {
		t.Fatalf("both inherited spellings should be scrubbed, got %q", got)
	}
	if got, err := os.ReadFile(sentinel); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("legacy sentinel changed: %q, %v", got, err)
	}
	if _, err := os.Stat(current); !os.IsNotExist(err) {
		t.Fatalf("pure PATH scrub created or migrated current state: %v", err)
	}
}

func TestScrubInheritedStashguardPATHWithoutRootsKeepsUnrelatedPath(t *testing.T) {
	path := strings.Join([]string{filepath.Join(t.TempDir(), "stashguard", "bin"), "", filepath.Join(t.TempDir(), "tools")}, string(os.PathListSeparator))
	if got := scrubInheritedTestStashguardPATH(path, "darwin", func(string) string { return "" }); got != path {
		t.Fatalf("a path with no bound state roots changed: %q, want %q", got, path)
	}
}
