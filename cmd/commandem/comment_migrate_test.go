package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestCommentMigrationPreviewValidatesNativeStateWithoutWrites(t *testing.T) {
	for _, fixture := range []struct {
		name, state, want string
	}{
		{"corrupt", `{"schema_version":2,"comments":[`, "decode collaboration store"},
		{"missing_schema", `{}`, "invalid collaboration store"},
		{"invalid", `{"schema_version":2,"notes":[{"id":"broken"}]}`, "invalid collaboration store"},
		{"future", `{"schema_version":99,"future_field":{"must":"survive"}}`, "newer commandem"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := newCommentMigrationFixture(t)
			if err := os.WriteFile(filepath.Join(root, "collaboration.json"), []byte(fixture.state), 0o600); err != nil {
				t.Fatal(err)
			}
			before := commentMigrationFiles(t, root)
			code, output := execVerb(t, "comment", "migrate-legacy", "--json")
			if code != 1 || !strings.Contains(output, fixture.want) {
				t.Fatalf("preview must refuse %s state: exit=%d output=%s", fixture.name, code, output)
			}
			if after := commentMigrationFiles(t, root); !reflect.DeepEqual(before, after) {
				t.Fatal("refused preview changed fixture files or created recovery state")
			}
		})
	}
}

func TestCommentMigrationPreviewRefusesChangedImmutableSourceWithoutWrites(t *testing.T) {
	root := newCommentMigrationFixture(t)
	if code, output := execVerb(t, "comment", "migrate-legacy", "--apply", "--json"); code != 0 {
		t.Fatalf("seed migration exit=%d output=%s", code, output)
	}
	activityPath := filepath.Join(root, "comments.jsonl")
	activity, err := os.ReadFile(activityPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(activityPath, []byte(strings.Replace(string(activity), "activity context", "changed immutable context", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	before := commentMigrationFiles(t, root)
	code, output := execVerb(t, "comment", "migrate-legacy", "--json")
	if code != 1 || !strings.Contains(output, "changed after migration") {
		t.Fatalf("preview must refuse changed source identity: exit=%d output=%s", code, output)
	}
	if strings.Contains(output, "changed immutable context") {
		t.Fatal("preview failure echoed legacy comment content")
	}
	if after := commentMigrationFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("conflicted preview changed native history, source, or backup files")
	}
}

func TestCommentMigrationPreviewPredictsCurrentPlanWithoutWrites(t *testing.T) {
	root := newCommentMigrationFixture(t)
	before := commentMigrationFiles(t, root)
	code, output := execVerb(t, "comment", "migrate-legacy", "--json")
	if code != 0 {
		t.Fatalf("preview exit=%d output=%s", code, output)
	}
	var preview struct {
		DryRun    bool                       `json:"dry_run"`
		Migration collabsync.MigrationReport `json:"migration"`
	}
	if err := json.Unmarshal([]byte(output), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.DryRun || preview.Migration.NotesAdded != 1 || preview.Migration.RevisionsAdded != 1 || preview.Migration.ThreadsAdded != 3 || preview.Migration.CommentsAdded != 3 || preview.Migration.BackupPath != "" {
		t.Fatalf("preview did not describe the planned migration: %+v", preview)
	}
	if after := commentMigrationFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("successful preview changed fixture files")
	}
	code, output = execVerb(t, "comment", "migrate-legacy", "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply exit=%d output=%s", code, output)
	}
	var applied struct {
		Migration collabsync.MigrationReport `json:"migration"`
	}
	if err := json.Unmarshal([]byte(output), &applied); err != nil {
		t.Fatal(err)
	}
	applied.Migration.BackupPath = ""
	if applied.Migration != preview.Migration {
		t.Fatalf("unchanged fixture preview=%+v apply=%+v", preview.Migration, applied.Migration)
	}
}

func newCommentMigrationFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	projectDir := filepath.Join(root, "project")
	if err := os.MkdirAll(projectDir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `name = "Demo"
forge = "none"
[[campaign]]
id = "c-01234567"
title = "Release"
status = "now"
[[campaign.comment]]
text = "campaign context"
at = "invalid-but-preserved"
[[mission]]
id = "m-01234567"
title = "Audit"
status = "now"
[[mission.comment]]
text = "mission context"
at = "2026-09-27T11:00:00Z"
`
	if err := os.WriteFile(filepath.Join(projectDir, registry.ManifestName), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Demo", WorkingDir: projectDir}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes", "demo.md"), []byte("private **scratchpad**\n\nexact body\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	activity := `{"id":"c-original","event_id":"commit:demo:abc","project":"Demo","text":"activity context","ts":"2026-09-27T12:00:00Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(root, "comments.jsonl"), []byte(activity), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func commentMigrationFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			files[path] = string(data)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}
