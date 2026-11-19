package swarmmerge

// Source-prepared RED control only. Copy into this package after the frozen
// qualification closes. No Git or subprocess runs; only fixture roots are read.
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func TestExecuteEnvironmentPreservesSupportRoot(t *testing.T) {
	for _, tc := range []struct {
		name    string
		aliases map[string]string
		want    string
	}{
		{"canonical_narrow_over_broad", map[string]string{"COMMANDEM_SUPPORT_DIR": "narrow"}, "narrow"},
		{"legacy_narrow_over_broad", map[string]string{"POLARIS_SUPPORT_DIR": "legacy-narrow"}, "legacy-narrow"},
		{"canonical_over_legacy_narrow", map[string]string{"COMMANDEM_SUPPORT_DIR": "narrow", "POLARIS_SUPPORT_DIR": "legacy-narrow"}, "narrow"},
		{"empty_canonical_uses_legacy", map[string]string{"COMMANDEM_SUPPORT_DIR": "", "POLARIS_SUPPORT_DIR": "legacy-narrow"}, "legacy-narrow"},
		{"blank_canonical_uses_legacy", map[string]string{"COMMANDEM_SUPPORT_DIR": " \t", "POLARIS_SUPPORT_DIR": "legacy-narrow"}, "legacy-narrow"},
		{"broad_only_healthy_opposite", nil, "broad"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"HOME", "USERPROFILE"} {
				t.Setenv(key, filepath.Join(root, "home"))
			}
			t.Setenv("COMMANDEM_HOME", filepath.Join(root, "broad"))
			t.Setenv("POLARIS_HOME", "")
			t.Setenv("COMMANDEM_SUPPORT_DIR", "")
			t.Setenv("POLARIS_SUPPORT_DIR", "")
			t.Setenv("COMMANDEM_TEST_ALLOW_STARTUP_SUPPORT_DIR", "")
			for key, value := range tc.aliases {
				if strings.TrimSpace(value) != "" {
					value = filepath.Join(root, value)
				}
				t.Setenv(key, value)
			}
			const canary = "OWNED_ENV_CANARY"
			for _, key := range []string{"COMMANDEM_UNLISTED_TEST_SECRET", "GIT_CONFIG_COUNT", "BASH_ENV"} {
				t.Setenv(key, canary)
			}
			parentRoot := support.CurrentDir()
			if parentRoot != filepath.Join(root, tc.want) {
				t.Fatal("fixture did not deliver its intended private parent support root")
			}
			actual := executeEnvironment()
			child := make(map[string]string, len(actual))
			for _, field := range actual {
				key, value, ok := strings.Cut(field, "=")
				if !ok {
					t.Fatal("environment builder emitted an invalid entry")
				}
				if _, exists := child[key]; exists {
					t.Fatal("environment builder emitted a duplicate key")
				}
				child[key] = value
				if value == canary {
					t.Error("environment builder forwarded an unapproved input")
				}
			}
			for key := range tc.aliases {
				if value, found := child[key]; !found || value != os.Getenv(key) {
					t.Errorf("support alias not preserved exactly: key=%s present=%t", key, found)
				}
			}
			// Simulate just the root inputs from the actual child environment.
			// CurrentDir is the existing lexical resolver; executeEnvironment
			// itself must remain a plain allowlist and never resolve state.
			for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR"} {
				t.Setenv(key, child[key])
			}
			if childRoot := support.CurrentDir(); childRoot != parentRoot {
				t.Error("child support root differs from the parent's selected private root")
			}
		})
	}
}
