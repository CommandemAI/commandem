package notion

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildProperties(t *testing.T) {
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	p := buildProperties(Row{
		Name: "Polaris", State: "attention",
		Action: "review the agent plan", WorkingDir: "/x/polaris",
	}, now)

	title := p["Name"].(map[string]any)["title"].([]any)
	if title[0].(map[string]any)["text"].(map[string]any)["content"] != "Polaris" {
		t.Errorf("Name title mismatch: %+v", p["Name"])
	}
	if p["State"].(map[string]any)["select"].(map[string]any)["name"] != "attention" {
		t.Errorf("State select mismatch: %+v", p["State"])
	}
	if got := p["Updated"].(map[string]any)["date"].(map[string]any)["start"]; got != "2026-05-15T12:00:00Z" {
		t.Errorf("Updated = %v, want RFC3339 UTC", got)
	}
	for _, k := range []string{"Name", "State", "Action", "WorkingDir", "Updated"} {
		if _, ok := p[k]; !ok {
			t.Errorf("missing property %q", k)
		}
	}
}

func TestLoadConfigEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	// Point ConfigPath at a temp file via HOME so the test is hermetic.
	t.Setenv("HOME", dir)
	cfgDir := filepath.Join(dir, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "notion.toml"),
		[]byte("token = \"file-tok\"\ndatabase_id = \"file-db\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// File-only: both come from the file.
	t.Setenv("COMMANDEM_NOTION_TOKEN", "")
	t.Setenv("COMMANDEM_NOTION_DB", "")
	c, err := LoadConfig()
	if err != nil || c.Token != "file-tok" || c.DatabaseID != "file-db" {
		t.Fatalf("file config: %+v err=%v", c, err)
	}

	// Env overrides token, file still supplies db.
	t.Setenv("COMMANDEM_NOTION_TOKEN", "env-tok")
	c, err = LoadConfig()
	if err != nil || c.Token != "env-tok" || c.DatabaseID != "file-db" {
		t.Fatalf("env-over-file: %+v err=%v", c, err)
	}
}

func TestLoadConfigUnconfiguredErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no notion.toml there
	t.Setenv("COMMANDEM_NOTION_TOKEN", "")
	t.Setenv("COMMANDEM_NOTION_DB", "")
	if _, err := LoadConfig(); err == nil {
		t.Error("expected error when neither env nor file configured")
	}
}
