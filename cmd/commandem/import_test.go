package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestImportJSONApplyMergedObserveOnly(t *testing.T) {
	home := t.TempDir()
	if strings.HasPrefix(home, "/tmp/") || strings.HasPrefix(home, "/private/tmp/") {
		t.Skip("agent discovery deliberately excludes projects beneath /tmp")
	}
	supportDir := filepath.Join(home, "commandem-state")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportDir)
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("GEMINI_CLI_HOME", home)
	repo := filepath.Join(home, "Code", "merged-demo")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	writeImportFixture(t, filepath.Join(home, ".claude", "projects", claude.EncodePath(repo), "claude-1.jsonl"), fmt.Sprintf("{\"cwd\":%q}\n", repo))
	writeImportFixture(t, filepath.Join(home, ".codex", "sessions", "codex-1.jsonl"), fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"cwd\":%q}}\n", repo))
	writeImportFixture(t, filepath.Join(home, ".gemini", "history", "merged", ".project_root"), repo)
	writeImportFixture(t, filepath.Join(home, ".gemini", "tmp", "merged", "chats", "session-1.jsonl"), "{}\n")
	before := map[string]map[string][]byte{}
	for _, root := range []string{"Code", ".claude", ".codex", ".gemini"} {
		before[root] = importFixtureBytes(t, filepath.Join(home, root))
	}

	code, output := execVerb(t, "import", "--apply", "--json")
	if code != 0 {
		t.Fatalf("import JSON apply exit=%d: %s", code, output)
	}
	var result struct {
		Candidates []importCandidate `json:"candidates"`
		Applied    bool              `json:"applied"`
	}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode import: %v\n%s", err, output)
	}
	want := []importCandidate{{WorkingDir: repo, SessionCount: 3, Agents: []string{"claude", "codex", "gemini"}}}
	if !result.Applied || !reflect.DeepEqual(result.Candidates, want) {
		t.Fatalf("discovery/result mismatch: %#v", result)
	}
	configs, err := registry.Load()
	if err != nil || len(configs) != 1 {
		t.Fatalf("JSON claimed applied=true but registry read-back has %d entries (err=%v)", len(configs), err)
	}
	cfg := configs[0]
	if cfg.Name != "merged-demo" || cfg.WorkingDir != repo || cfg.IsPeriodic() || cfg.IsLongRunning() || cfg.RunCommand != "" || cfg.DeployCommand != "" {
		t.Fatalf("import did not register an observe-only project: %#v", cfg)
	}
	if _, err := os.Stat(filepath.Join(repo, "commandem.toml")); !os.IsNotExist(err) {
		t.Fatalf("import wrote a project manifest: %v", err)
	}
	for root, want := range before {
		if !reflect.DeepEqual(want, importFixtureBytes(t, filepath.Join(home, root))) {
			t.Fatalf("JSON apply changed project or provider source bytes under %s", root)
		}
	}
}

func importFixtureBytes(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		files[path], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func writeImportFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
