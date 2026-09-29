package collabsync

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNativeThreadsCRUDForEveryStableTargetKind(t *testing.T) {
	store := NewNativeStore(filepath.Join(t.TempDir(), "collaboration.json"))
	now := time.Date(2026, 9, 28, 4, 0, 0, 0, time.FixedZone("fixture", -4*60*60))
	store.now = func() time.Time { now = now.Add(time.Second); return now }
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	targets := []TargetRef{
		{Kind: TargetProject, ProjectID: "Demo", ObjectID: "Demo", DisplayPath: "Demo"},
		{Kind: TargetCampaign, ProjectID: "Demo", ObjectID: "c-1234abcd", DisplayPath: "Demo / Release"},
		{Kind: TargetMission, ProjectID: "Demo", ObjectID: "m-deadbeef", DisplayPath: "Demo / Audit"},
	}
	for _, target := range targets {
		created, err := store.AddComment(target, CommentMutation{Body: "first", Author: author})
		if err != nil {
			t.Fatalf("add %s: %v", target.Kind, err)
		}
		reply, err := store.AddComment(target, CommentMutation{Body: "reply", ParentID: created.ID, Author: author})
		if err != nil || reply.ParentID != created.ID {
			t.Fatalf("reply %s: %+v, %v", target.Kind, reply, err)
		}
		edited, err := store.EditComment(target, created.ID, "edited", author)
		if err != nil || edited.Body != "edited" || edited.Revision == created.Revision {
			t.Fatalf("edit %s: %+v, %v", target.Kind, edited, err)
		}
		deleted, err := store.DeleteComment(target, reply.ID, author)
		if err != nil || !deleted.Tombstone || deleted.Body != "" {
			t.Fatalf("delete %s: %+v, %v", target.Kind, deleted, err)
		}
		view, err := store.ReadThread(target)
		if err != nil || !view.Exists || len(view.Comments) != 2 || len(view.Revisions) != 4 {
			t.Fatalf("view %s: %+v, %v", target.Kind, view, err)
		}
		if _, err := store.EditComment(target, reply.ID, "resurrect", author); err == nil {
			t.Fatalf("edit resurrected deleted %s comment", target.Kind)
		}
	}
	state, _, err := store.Load()
	if err != nil || state.SchemaVersion != NativeStoreSchemaVersion || ValidateNativeState(state) != nil {
		t.Fatalf("stored state invalid: version=%d err=%v validate=%v", state.SchemaVersion, err, ValidateNativeState(state))
	}
	info, err := os.Stat(store.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("store mode = %v, err=%v", info.Mode().Perm(), err)
	}
}

func TestThreadCountsAreContentFreeDeterministicAndExcludeTombstones(t *testing.T) {
	store := NewNativeStore(filepath.Join(t.TempDir(), "native.json"))
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	project := TargetRef{Kind: TargetProject, ProjectID: "Demo", ObjectID: "Demo"}
	mission := TargetRef{Kind: TargetMission, ProjectID: "Demo", ObjectID: "m-1234abcd"}
	other := TargetRef{Kind: TargetProject, ProjectID: "Other", ObjectID: "Other"}
	if _, err := store.EnsureThread(project, VisibilityProject); err != nil {
		t.Fatal(err)
	}
	comment, err := store.AddComment(mission, CommentMutation{Body: "sensitive body", Author: author})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddComment(mission, CommentMutation{Body: "kept", Author: author}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteComment(mission, comment.ID, author); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddComment(other, CommentMutation{Body: "not this project", Author: author}); err != nil {
		t.Fatal(err)
	}

	counts, _, err := store.ThreadCounts("Demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != 2 || counts[0].Target.Kind != TargetMission || counts[0].Count != 1 ||
		counts[1].Target.Kind != TargetProject || counts[1].Count != 0 {
		t.Fatalf("counts = %+v", counts)
	}
	encoded, err := json.Marshal(counts)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte("sensitive")) || bytes.Contains(encoded, []byte("kept")) {
		t.Fatalf("count projection leaked bodies: %s", encoded)
	}
	all, _, err := store.ThreadCountsAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].Target.ProjectID != "Demo" || all[2].Target.ProjectID != "Other" {
		t.Fatalf("fleet counts are not deterministic by project and target: %+v", all)
	}
}

func TestProjectThreadIsNotAnActivityEventAlias(t *testing.T) {
	store := NewNativeStore(filepath.Join(t.TempDir(), "collaboration.json"))
	store.now = func() time.Time { return time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC) }
	_, err := store.MigrateLegacy(LegacyInput{ActivityComments: []LegacyActivityComment{{ID: "legacy-comment", EventID: "commit:Demo:abc", ProjectID: "Demo", Text: "event-specific", Timestamp: time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)}}})
	if err != nil {
		t.Fatal(err)
	}
	project := TargetRef{Kind: TargetProject, ProjectID: "Demo", ObjectID: "Demo"}
	view, err := store.ReadThread(project)
	if err != nil || view.Exists || len(view.Comments) != 0 {
		t.Fatalf("activity comment leaked into Project thread: %+v, %v", view, err)
	}
	if _, err := store.AddComment(project, CommentMutation{Body: "project discussion", Author: AuthorRef{Kind: AuthorHuman, ID: "owner"}}); err != nil {
		t.Fatal(err)
	}
	state, _, _ := store.Load()
	if len(state.Threads) != 2 {
		t.Fatalf("wanted distinct Project and activity threads: %+v", state.Threads)
	}
}

func TestThreadIdentityRefusesTitlesPositionsAndCrossTargetMutation(t *testing.T) {
	store := NewNativeStore(filepath.Join(t.TempDir(), "collaboration.json"))
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	bad := []TargetRef{
		{Kind: TargetProject, ProjectID: "Demo", ObjectID: "1"},
		{Kind: TargetCampaign, ProjectID: "Demo", ObjectID: "Release title"},
		{Kind: TargetCampaign, ProjectID: "Demo", ObjectID: "m-deadbeef"},
		{Kind: TargetMission, ProjectID: "Demo", ObjectID: "3"},
	}
	for _, target := range bad {
		if _, err := store.AddComment(target, CommentMutation{Body: "no", Author: author}); err == nil {
			t.Fatalf("accepted unstable target %+v", target)
		}
	}
	one := TargetRef{Kind: TargetMission, ProjectID: "Demo", ObjectID: "m-11111111"}
	two := TargetRef{Kind: TargetMission, ProjectID: "Demo", ObjectID: "m-22222222"}
	comment, err := store.AddComment(one, CommentMutation{Body: "one", Author: author})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.EditComment(two, comment.ID, "redirect", author); err == nil {
		t.Fatal("cross-target edit was accepted")
	}
}

func TestThreadStoreQuarantineAndFutureSchemaFailClosed(t *testing.T) {
	target := TargetRef{Kind: TargetProject, ProjectID: "Demo", ObjectID: "Demo"}
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	t.Run("corruption", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "collaboration.json")
		if err := os.WriteFile(path, []byte("{not-json"), 0o600); err != nil {
			t.Fatal(err)
		}
		store := NewNativeStore(path)
		view, err := store.ReadThread(target)
		if err != nil || view.Recovery.QuarantinedPath == "" || view.Exists {
			t.Fatalf("recovery = %+v, err=%v", view, err)
		}
		if _, err := os.Stat(view.Recovery.QuarantinedPath); err != nil {
			t.Fatalf("quarantined source missing: %v", err)
		}
		if _, err := store.AddComment(target, CommentMutation{Body: "after recovery", Author: author}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("future schema", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "collaboration.json")
		body, _ := json.Marshal(NativeState{SchemaVersion: NativeStoreSchemaVersion + 1})
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		store := NewNativeStore(path)
		if _, err := store.ReadThread(target); err != nil {
			t.Fatalf("future state should remain inspectable: %v", err)
		}
		if _, err := store.AddComment(target, CommentMutation{Body: "must refuse", Author: author}); err == nil || !strings.Contains(err.Error(), "newer commandem") {
			t.Fatalf("future writer refusal = %v", err)
		}
	})
}

func TestExplicitLegacyMigrationPreservesMeaningsAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	store := NewNativeStore(filepath.Join(dir, "collaboration.json"))
	store.now = func() time.Time { return time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC) }
	input := LegacyInput{Projects: []LegacyProject{{
		ProjectID: "Demo", ProjectName: "Demo",
		Scratchpad: &LegacyScratchpad{SourcePath: "/fixture/notes/demo.md", Body: "private scratchpad", ModifiedAt: time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC)},
		Campaigns:  []LegacyCampaign{{ObjectID: "c-1234abcd", Comments: []LegacyComment{{SourceID: "campaign-old", Text: "campaign history", Timestamp: "2026-09-01T02:00:00Z"}}}},
		Missions:   []LegacyMission{{ObjectID: "m-deadbeef", Comments: []LegacyComment{{SourceID: "mission-old", Text: "mission history", Timestamp: "2026-09-01T03:00:00Z"}}}},
	}}}
	first, err := store.MigrateLegacy(input)
	if err != nil || first.BackupPath == "" || first.NotesAdded != 1 || first.CommentsAdded != 2 {
		t.Fatalf("migration = %+v, %v", first, err)
	}
	second, err := store.MigrateLegacy(input)
	if err != nil || second.AlreadyMigrated != 3 || second.BackupPath != "" {
		t.Fatalf("idempotent migration = %+v, %v", second, err)
	}
	for _, target := range []TargetRef{{Kind: TargetCampaign, ProjectID: "Demo", ObjectID: "c-1234abcd"}, {Kind: TargetMission, ProjectID: "Demo", ObjectID: "m-deadbeef"}} {
		view, err := store.ReadThread(target)
		if err != nil || len(view.Comments) != 1 || view.Comments[0].Provenance.Origin != OriginLegacy {
			t.Fatalf("legacy thread %+v: %+v, %v", target, view, err)
		}
	}
	projectView, _ := store.ReadThread(TargetRef{Kind: TargetProject, ProjectID: "Demo", ObjectID: "Demo"})
	if projectView.Exists {
		t.Fatal("scratchpad was silently merged into Project comments")
	}
	state, _, _ := store.Load()
	if len(state.Notes) != 1 || len(state.NoteRevisions) != 1 || state.NoteRevisions[0].Body != "private scratchpad" {
		t.Fatalf("scratchpad meaning lost: %+v", state)
	}
	if err := store.RestoreMigrationBackup(first.BackupPath); err != nil {
		t.Fatal(err)
	}
	restored, _, _ := store.Load()
	if len(restored.Notes)+len(restored.Comments)+len(restored.Threads) != 0 {
		t.Fatalf("rollback did not restore pre-migration state: %+v", restored)
	}
}
