package support

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The Swift resolver consumes this same precedence table. $DEFAULT is each
// platform's injected/private native default, not an owner's actual home.
func TestSupportRootPrecedenceMatchesSharedContract(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the shared support-root contract")
	}
	path := filepath.Join(filepath.Dir(source), "..", "..", "contract", "support-root-cases.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SchemaVersion int `json:"schema_version"`
		Cases         []struct {
			Name        string            `json:"name"`
			Environment map[string]string `json:"environment"`
			Expected    string            `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.SchemaVersion != 1 || len(fixture.Cases) == 0 {
		t.Fatal("shared support-root contract must contain version1 cases")
	}
	aliases := map[string]bool{"COMMANDEM_SUPPORT_DIR": true, "POLARIS_SUPPORT_DIR": true, "COMMANDEM_HOME": true, "POLARIS_HOME": true}
	names := map[string]bool{}
	for _, tc := range fixture.Cases {
		if tc.Name == "" || names[tc.Name] {
			t.Fatal("shared support-root cases require distinct names")
		}
		names[tc.Name] = true
		t.Run(tc.Name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			home := filepath.Join(root, "home")
			for key, value := range map[string]string{
				"HOME": home, "USERPROFILE": home, "CFFIXED_USER_HOME": home,
				"XDG_DATA_HOME": filepath.Join(root, "xdg-data"), "XDG_STATE_HOME": filepath.Join(root, "xdg-state"),
				"XDG_CACHE_HOME": filepath.Join(root, "xdg-cache"), "LOCALAPPDATA": filepath.Join(root, "local-appdata"),
				"APPDATA": filepath.Join(root, "roaming-appdata"),
			} {
				if err := os.MkdirAll(value, 0o700); err != nil {
					t.Fatal(err)
				}
				t.Setenv(key, value)
			}
			for key := range aliases {
				t.Setenv(key, "")
			}
			t.Setenv("COMMANDEM_TEST_ALLOW_STARTUP_SUPPORT_DIR", "")
			for key, value := range tc.Environment {
				if !aliases[key] || (strings.TrimSpace(value) != "" && !strings.HasPrefix(strings.TrimSpace(value), "$ROOT/")) {
					t.Fatalf("contract case contains a non-fixture environment entry: %s", key)
				}
				t.Setenv(key, strings.ReplaceAll(value, "$ROOT", root))
			}
			var expected string
			if tc.Expected == "$DEFAULT" {
				switch runtime.GOOS {
				case "darwin":
					expected = filepath.Join(home, "Library", "Application Support", "commandem")
				case "windows":
					// Existing testHomeOverride honors this fixture's changed HOME.
					expected = filepath.Join(home, ".local", "share", "commandem")
				default:
					expected = filepath.Join(root, "xdg-data", "commandem")
				}
			} else if strings.HasPrefix(tc.Expected, "$ROOT/") {
				expected = strings.ReplaceAll(tc.Expected, "$ROOT", root)
			} else {
				t.Fatal("shared expected root must name only $DEFAULT or $ROOT/subpath")
			}
			for name, resolve := range map[string]func() string{"Dir": Dir, "CurrentDir": CurrentDir} {
				if got := resolve(); filepath.Clean(got) != filepath.Clean(expected) {
					t.Errorf("%s=%q, shared contract wants %q", name, got, expected)
				}
			}
		})
	}
}
