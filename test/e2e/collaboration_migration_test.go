package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

type collaborationMigrationResponse struct {
	DryRun    bool                       `json:"dry_run"`
	Migration collabsync.MigrationReport `json:"migration"`
}

func TestCollaborationLegacyMigrationCLIPlansPreservesAndReplays(t *testing.T) {
	t.Parallel()
	c, supportDir, sources := collaborationMigrationCLI(t)
	env := []string{"COMMANDEM_HOME=" + supportDir}
	before := collaborationMigrationFiles(t, c.home)
	out, stderr, code := c.runEnv(env, "comment", "migrate-legacy", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("preview exit=%d stderr=%s", code, stderr)
	}
	var preview collaborationMigrationResponse
	if err := json.Unmarshal([]byte(out), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.DryRun || preview.Migration.BatchID == "" || preview.Migration.NotesAdded != 1 || preview.Migration.RevisionsAdded != 1 || preview.Migration.ThreadsAdded != 3 || preview.Migration.CommentsAdded != 3 || preview.Migration.BackupPath != "" {
		t.Fatalf("preview lacks exact current plan: %+v", preview)
	}
	for _, body := range []string{"private **scratchpad**", "campaign context", "mission context", "activity context"} {
		if strings.Contains(out, body) {
			t.Fatalf("migration preview echoed content: %q", body)
		}
	}
	if after := collaborationMigrationFiles(t, c.home); !reflect.DeepEqual(before, after) {
		t.Fatal("actual CLI preview created or changed files")
	}

	out, stderr, code = c.runEnv(env, "comment", "migrate-legacy", "--apply", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("apply exit=%d stderr=%s", code, stderr)
	}
	var applied collaborationMigrationResponse
	if err := json.Unmarshal([]byte(out), &applied); err != nil {
		t.Fatal(err)
	}
	backupPath := applied.Migration.BackupPath
	if applied.DryRun || backupPath == "" {
		t.Fatalf("apply did not provide its backup: %+v", applied)
	}
	applied.Migration.BackupPath = ""
	if applied.Migration != preview.Migration {
		t.Fatalf("unchanged preview=%+v apply=%+v", preview.Migration, applied.Migration)
	}
	nativePath := filepath.Join(supportDir, "collaboration.json")
	for _, path := range []string{nativePath, backupPath} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("private migration file mode path=%s info=%v err=%v", path, info, err)
		}
	}
	for path, source := range sources {
		if current, err := os.ReadFile(path); err != nil || string(current) != source {
			t.Fatalf("migration changed original source %s: %v", path, err)
		}
	}
	nativeBytes, err := os.ReadFile(nativePath)
	if err != nil {
		t.Fatal(err)
	}
	var state collabsync.NativeState
	if err := json.Unmarshal(nativeBytes, &state); err != nil || collabsync.ValidateNativeState(state) != nil {
		t.Fatalf("native state is invalid: %v", err)
	}
	if len(state.Notes) != 1 || state.Notes[0].Visibility != collabsync.VisibilityPrivate || len(state.NoteRevisions) != 1 || state.NoteRevisions[0].Body != sources[filepath.Join(supportDir, "notes", "demo.md")] || len(state.Migrations) != 4 || len(state.Comments) != 3 {
		t.Fatal("migration lost private Note body or source identity records")
	}
	threads := map[string]collabsync.CommentThread{}
	for _, thread := range state.Threads {
		threads[thread.ID] = thread
	}
	seen := map[string]bool{}
	for _, comment := range state.Comments {
		thread := threads[comment.ThreadID]
		if comment.Provenance.Origin != collabsync.OriginLegacy || comment.Author.Kind != collabsync.AuthorUnknown || thread.Visibility != collabsync.VisibilityPrivate || thread.Target.ProjectID != "Demo" {
			t.Fatal("migration changed legacy attribution, target, or privacy")
		}
		switch comment.Body {
		case "campaign context":
			seen["campaign"] = thread.Target.Kind == collabsync.TargetCampaign && thread.Target.ObjectID == "c-01234567"
		case "mission context":
			seen["mission"] = thread.Target.Kind == collabsync.TargetMission && thread.Target.ObjectID == "m-01234567"
		case "activity context":
			seen["activity"] = thread.Target.Kind == collabsync.TargetProject && comment.Provenance.RemoteID == "commit:demo:abc/c-original"
		}
	}
	if !seen["campaign"] || !seen["mission"] || !seen["activity"] {
		t.Fatalf("original source bodies or exact targets lost: %v", seen)
	}
	malformedTimestamp := false
	for _, record := range state.Migrations {
		malformedTimestamp = malformedTimestamp || record.OriginalTimestamp == "invalid-but-preserved"
	}
	if !malformedTimestamp {
		t.Fatal("migration lost malformed original timestamp")
	}
	for _, args := range [][]string{
		{"comment", "thread", "Demo", "--campaign-id", "c-01234567", "--json"},
		{"comment", "thread", "Demo", "--mission-id", "m-01234567", "--json"},
	} {
		out, stderr, code = c.runEnv(env, args...)
		var view struct {
			LocalComments collabsync.ThreadView `json:"local_comments"`
		}
		if err := json.Unmarshal([]byte(out), &view); code != 0 || stderr != "" || err != nil || len(view.LocalComments.Comments) != 1 {
			t.Fatalf("migrated native thread unreadable: exit=%d stderr=%s decode=%v", code, stderr, err)
		}
	}
	beforeReplay := collaborationMigrationFiles(t, c.home)
	for _, args := range [][]string{
		{"comment", "migrate-legacy", "--json"},
		{"comment", "migrate-legacy", "--apply", "--json"},
	} {
		out, stderr, code = c.runEnv(env, args...)
		var replay collaborationMigrationResponse
		if err := json.Unmarshal([]byte(out), &replay); code != 0 || stderr != "" || err != nil || replay.Migration.AlreadyMigrated != 4 || replay.Migration.BackupPath != "" || replay.Migration.NotesAdded+replay.Migration.RevisionsAdded+replay.Migration.ThreadsAdded+replay.Migration.CommentsAdded != 0 {
			t.Fatalf("replay contract exit=%d stderr=%s result=%+v decode=%v", code, stderr, replay, err)
		}
	}
	if after := collaborationMigrationFiles(t, c.home); !reflect.DeepEqual(beforeReplay, after) {
		t.Fatal("migration preview or apply replay changed files")
	}

	activityPath := filepath.Join(supportDir, "comments.jsonl")
	if err := os.WriteFile(activityPath, []byte(strings.Replace(sources[activityPath], "activity context", "changed immutable context", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	beforeConflict := collaborationMigrationFiles(t, c.home)
	for _, args := range [][]string{
		{"comment", "migrate-legacy", "--json"},
		{"comment", "migrate-legacy", "--apply", "--json"},
	} {
		out, stderr, code = c.runEnv(env, args...)
		if code != 1 || out != "" || !strings.Contains(stderr, "changed after migration") || strings.Contains(stderr, "changed immutable context") {
			t.Fatalf("conflict must refuse cleanly: exit=%d stdout=%s stderr=%s", code, out, stderr)
		}
	}
	if after := collaborationMigrationFiles(t, c.home); !reflect.DeepEqual(beforeConflict, after) {
		t.Fatal("conflicted CLI preview/apply changed native state, source, or backup")
	}
}

func TestCollaborationLegacyMigrationCLIPreviewRefusesCorruptAndFutureState(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct {
		name, state, want string
	}{
		{"corrupt", `{"schema_version":2,"notes":[`, "decode collaboration store"},
		{"missing_schema", `{}`, "invalid collaboration store"},
		{"invalid", `{"schema_version":2,"notes":[{"id":"broken"}]}`, "invalid collaboration store"},
		{"future", `{"schema_version":99,"future_field":{"must":"survive"}}`, "newer commandem"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			c, supportDir, _ := collaborationMigrationCLI(t)
			if err := os.WriteFile(filepath.Join(supportDir, "collaboration.json"), []byte(fixture.state), 0o600); err != nil {
				t.Fatal(err)
			}
			before := collaborationMigrationFiles(t, c.home)
			out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + supportDir}, "comment", "migrate-legacy", "--json")
			if code != 1 || out != "" || !strings.Contains(stderr, fixture.want) {
				t.Fatalf("preview must refuse %s state: exit=%d stdout=%s stderr=%s", fixture.name, code, out, stderr)
			}
			if after := collaborationMigrationFiles(t, c.home); !reflect.DeepEqual(before, after) {
				t.Fatal("refused real CLI preview changed files or quarantined state")
			}
		})
	}
}

func collaborationMigrationCLI(t *testing.T) (*cli, string, map[string]string) {
	t.Helper()
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "support")
	projectDir := filepath.Join(c.home, "project")
	if err := os.MkdirAll(projectDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(supportDir, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{
		filepath.Join(projectDir, "commandem.toml"): `name = "Demo"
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
`,
		filepath.Join(supportDir, "notes", "demo.md"): "private **scratchpad**\n\nexact body\n",
		filepath.Join(supportDir, "comments.jsonl"):   `{"id":"c-original","event_id":"commit:demo:abc","project":"Demo","text":"activity context","ts":"2026-09-27T12:00:00Z"}` + "\n",
	}
	for path, data := range sources {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + supportDir}, "add", projectDir); code != 0 {
		t.Fatalf("register fixture exit=%d stdout=%s stderr=%s", code, out, stderr)
	}
	return c, supportDir, sources
}

func collaborationMigrationFiles(t *testing.T, root string) map[string]string {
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
