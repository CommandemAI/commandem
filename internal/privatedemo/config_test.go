package privatedemo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (Config, map[string]string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	c := Config{Root: root, Home: filepath.Join(root, "commandem"), Support: filepath.Join(root, "swift-support"), Codex: filepath.Join(root, "codex"), Claude: filepath.Join(root, "claude"), Workspaces: filepath.Join(root, "workspaces")}
	for _, d := range []string{c.Home, c.Support, c.Codex, c.Claude, c.Workspaces} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, MarkerName), []byte(`{"schema_version":1,"purpose":"p2-private-demo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.Home, "agents.runner.stop"), []byte("stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return c, map[string]string{"COMMANDEM_PRIVATE_DEMO": "1", "COMMANDEM_PRIVATE_DEMO_ROOT": root, "COMMANDEM_HOME": c.Home, "COMMANDEM_SUPPORT_DIR": c.Support, "CODEX_HOME": c.Codex, "CLAUDE_CONFIG_DIR": c.Claude, "COMMANDEM_NO_DOTENV": "1"}
}

func lookup(m map[string]string) Lookup {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestAdmissionAndWorkspaceBoundary(t *testing.T) {
	c, env := fixture(t)
	got, err := Admit(lookup(env))
	if err != nil || got != c {
		t.Fatalf("valid admission: %v", err)
	}
	if _, err := c.WorkspacePath(filepath.Join(c.Workspaces, "new-project"), false); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{c.Workspaces, filepath.Join(c.Root, "foreign"), filepath.Join(c.Workspaces, "nested", "project"), "relative"} {
		if _, err := c.WorkspacePath(p, false); err == nil {
			t.Fatalf("unsafe path admitted: %s", p)
		}
	}
}

func TestAdmissionRefusals(t *testing.T) {
	cases := map[string]func(Config, map[string]string){
		"empty_mode":      func(_ Config, e map[string]string) { e["COMMANDEM_PRIVATE_DEMO"] = "" },
		"missing_mode":    func(_ Config, e map[string]string) { delete(e, "COMMANDEM_PRIVATE_DEMO") },
		"missing_root":    func(_ Config, e map[string]string) { delete(e, "COMMANDEM_PRIVATE_DEMO_ROOT") },
		"relative_root":   func(_ Config, e map[string]string) { e["COMMANDEM_PRIVATE_DEMO_ROOT"] = "relative" },
		"owner_binding":   func(_ Config, e map[string]string) { e["CODEX_HOME"] = "/foreign" },
		"dotenv":          func(_ Config, e map[string]string) { e["COMMANDEM_NO_DOTENV"] = "0" },
		"legacy_conflict": func(_ Config, e map[string]string) { e["POLARIS_HOME"] = "/foreign" },
		"unsafe_mode":     func(c Config, _ map[string]string) { os.Chmod(c.Root, 0o755) },
		"marker_schema": func(c Config, _ map[string]string) {
			os.WriteFile(filepath.Join(c.Root, MarkerName), []byte(`{"schema_version":2,"purpose":"p2-private-demo"}`), 0o600)
		},
		"marker_tail": func(c Config, _ map[string]string) {
			os.WriteFile(filepath.Join(c.Root, MarkerName), []byte(`{"schema_version":1,"purpose":"p2-private-demo"} junk`), 0o600)
		},
		"marker_duplicate": func(c Config, _ map[string]string) {
			os.WriteFile(filepath.Join(c.Root, MarkerName), []byte(`{"schema_version":2,"schema_version":1,"purpose":"p2-private-demo"}`), 0o600)
		},
		"legacy_request":    func(_ Config, e map[string]string) { e["POLARIS_PRIVATE_DEMO"] = "1" },
		"marker_permission": func(c Config, _ map[string]string) { os.Chmod(filepath.Join(c.Root, MarkerName), 0o644) },
		"symlink":           func(c Config, _ map[string]string) { os.Symlink("/foreign", filepath.Join(c.Home, "link")) },
		"provider_auth": func(c Config, _ map[string]string) {
			os.WriteFile(filepath.Join(c.Codex, "auth.json"), []byte("fictional"), 0o600)
		},
		"brake_absent": func(c Config, _ map[string]string) { os.Remove(filepath.Join(c.Home, "agents.runner.stop")) },
		"brake_wrong": func(c Config, _ map[string]string) {
			os.WriteFile(filepath.Join(c.Home, "agents.runner.stop"), []byte("start"), 0o600)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c, e := fixture(t)
			mutate(c, e)
			_, err := Admit(lookup(e))
			if err == nil || !strings.HasPrefix(err.Error(), "private_demo_") {
				t.Fatalf("must refuse, got %v", err)
			}
		})
	}
}

func TestRequestedDoesNotFallThrough(t *testing.T) {
	if Requested(lookup(map[string]string{})) {
		t.Fatal("absent should retain normal mode")
	}
	for _, e := range []map[string]string{{"COMMANDEM_PRIVATE_DEMO": ""}, {"COMMANDEM_PRIVATE_DEMO_ROOT": ""}, {"COMMANDEM_PRIVATE_DEMO": "0"}, {"COMMANDEM_PRIVATE_DEMO_CLI_SHA256": ""}, {"POLARIS_PRIVATE_DEMO_ROOT": ""}} {
		if !Requested(lookup(e)) {
			t.Fatal("malformed opt-in fell through")
		}
	}
}
