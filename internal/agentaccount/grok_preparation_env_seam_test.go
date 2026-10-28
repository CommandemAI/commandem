//go:build darwin || linux

package agentaccount

// The root-delivery seam constructs an environment; it executes no binary.
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/grokbin"
)

func TestGrokPreparationAccountToEnvAtRootDelivery(t *testing.T) {
	f := grokPrepR1New(t)
	// An inert executable file satisfies EnvAt's file-shape check; there is
	// intentionally no exec.Command, start, help, version, or provider call.
	bin := filepath.Join(f.root, "inert-grok")
	if err := os.WriteFile(bin, []byte("inert owned fixture; never execute\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(bin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XAI_API_KEY", "synthetic-parent-key-canary")
	t.Setenv("HTTPS_PROXY", "synthetic-parent-proxy-canary")
	roots := map[string]bool{}
	for _, name := range []string{"synthetic-a", "synthetic-b"} {
		added, err := Add("grok", name)
		if err != nil {
			t.Fatalf("GROK_ENV_SEAM_REQUIRES_METADATA_SUPPORT: %v", err)
		}
		selected, err := Resolve("grok", name)
		grokPrepR1RequireProfile(t, "GROK_ENV_SEAM_ACCOUNT_SELECTED", selected, err, name, added.Home)
		if roots[selected.Home] {
			t.Fatal("GROK_ENV_SEAM_ROOTS_DISJOINT")
		}
		roots[selected.Home] = true
		grokPrepR1EnvAt(t, bin, selected.RuntimeHome("grok"))
	}
	explicit := grokPrepR1PrivateDir(t, filepath.Join(f.root, "explicit-default"))
	t.Setenv("GROK_HOME", explicit)
	selected, err := Resolve("grok", DefaultName)
	grokPrepR1RequireProfile(t, "GROK_ENV_SEAM_DEFAULT_SELECTED", selected, err, DefaultName, explicit)
	grokPrepR1EnvAt(t, bin, selected.RuntimeHome("grok"))
}

func grokPrepR1EnvAt(t *testing.T, bin, root string) {
	t.Helper()
	env, err := grokbin.EnvAt(bin, root)
	if err != nil {
		t.Fatalf("GROK_ACCOUNT_ROOT_REACHES_EXISTING_ENVAT: %v", err)
	}
	values := map[string]string{}
	for _, kv := range env {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			t.Fatal("INVALID env fixture entry")
		}
		if _, duplicate := values[key]; duplicate {
			t.Fatalf("GROK_ENV_SEAM_NO_DUPLICATE_KEY: %s", key)
		}
		values[key] = value
		if strings.Contains(value, "synthetic-parent-") {
			t.Fatal("GROK_ENV_SEAM_PARENT_SECRET_OR_PROXY_EXCLUDED")
		}
	}
	child := filepath.Join(root, "commandem")
	expected := map[string]string{
		"GROK_HOME": root, "HOME": filepath.Join(child, "home"), "TMPDIR": filepath.Join(child, "tmp"),
		"XDG_CONFIG_HOME": filepath.Join(child, "home", ".config"),
		"XDG_CACHE_HOME":  filepath.Join(child, "home", ".cache"),
		"XDG_DATA_HOME":   filepath.Join(child, "home", ".local", "share"),
	}
	for key, want := range expected {
		if values[key] != want {
			t.Fatalf("GROK_ENV_SEAM_EXACT_SELECTED_ROOT: key=%s", key)
		}
	}
	for _, key := range []string{"XAI_API_KEY", "HTTPS_PROXY"} {
		if _, ok := values[key]; ok {
			t.Fatalf("GROK_ENV_SEAM_PARENT_KEY_EXCLUDED: %s", key)
		}
	}
}
