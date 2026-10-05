package collabsync

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestCollectLegacyReadsExactSourcesAndRefusesCorruptActivity(t *testing.T) {
	root := t.TempDir()
	notesDir := filepath.Join(root, "notes")
	if err := os.MkdirAll(notesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scratchpad := "- [2026-09-01 12:03] first\n\nraw **markdown** without legacy shape\n"
	notePath := filepath.Join(notesDir, registry.Slug("Demo Project")+".md")
	if err := os.WriteFile(notePath, []byte(scratchpad), 0o644); err != nil {
		t.Fatal(err)
	}
	activityPath := filepath.Join(root, "comments.jsonl")
	activity := `{"id":"c-1","event_id":"commit:demo:abc","project":"Demo Project","text":"audit context","ts":"2026-09-27T12:00:00Z"}` + "\n"
	if err := os.WriteFile(activityPath, []byte(activity), 0o644); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{{
		Name:      "Demo Project",
		Campaigns: []registry.Campaign{{Title: "Release", Comments: []registry.CampaignComment{{Text: "campaign note", At: "not-a-time"}}}},
		Missions:  []registry.Mission{{Id: "m-deadbeef", Title: "Ship", Comments: []registry.MissionComment{{Text: "mission note", At: "2026-09-27T12:01:00Z"}}}},
	}}

	input, err := CollectLegacy(configs, LegacyPaths{NotesDir: notesDir, ActivityComments: activityPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Projects) != 1 || input.Projects[0].Scratchpad == nil || input.Projects[0].Scratchpad.Body != scratchpad {
		t.Fatalf("scratchpad changed: %+v", input.Projects)
	}
	if got := input.Projects[0].Missions[0].ObjectID; got != "m-deadbeef" {
		t.Fatalf("durable mission id = %q", got)
	}
	if got := input.Projects[0].Campaigns[0].Comments[0]; got.Text != "campaign note" || got.Timestamp != "not-a-time" || got.SourceID == "" {
		t.Fatalf("campaign comment = %+v", got)
	}
	if len(input.ActivityComments) != 1 || input.ActivityComments[0].EventID != "commit:demo:abc" || input.ActivityComments[0].ID != "c-1" {
		t.Fatalf("activity comments = %+v", input.ActivityComments)
	}

	if err := os.WriteFile(activityPath, []byte(activity+"{broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CollectLegacy(configs, LegacyPaths{NotesDir: notesDir, ActivityComments: activityPath}); err == nil || !strings.Contains(err.Error(), "line 2 is corrupt") {
		t.Fatalf("corrupt legacy activity error = %v", err)
	}
	if got, _ := os.ReadFile(activityPath); string(got) != activity+"{broken\n" {
		t.Fatal("collector modified corrupt legacy source")
	}
}

func TestMigrateLegacyPreservesIdentityMeaningAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	store := NewNativeStore(path)
	fixedNow := time.Date(2026, 9, 28, 2, 30, 0, 0, time.UTC)
	store.now = func() time.Time { return fixedNow }
	input := comprehensiveLegacyInput()

	report, err := store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	if report.NotesAdded != 1 || report.RevisionsAdded != 1 || report.ThreadsAdded != 3 || report.CommentsAdded != 3 || report.BackupPath == "" {
		t.Fatalf("report = %+v", report)
	}
	assertMode(t, path, 0o600)
	assertMode(t, report.BackupPath, 0o600)
	state, load, err := store.Load()
	if err != nil || load.QuarantinedPath != "" {
		t.Fatalf("load = %+v, %v", load, err)
	}
	if got := state.NoteRevisions[0].Body; got != input.Projects[0].Scratchpad.Body {
		t.Fatalf("scratchpad body changed:\n%q", got)
	}
	if state.Notes[0].Visibility != VisibilityPrivate || state.Notes[0].CreatedBy.Kind != AuthorUnknown {
		t.Fatalf("scratchpad semantics = %+v", state.Notes[0])
	}
	byProvider := map[string]CommentEntry{}
	for _, comment := range state.Comments {
		byProvider[comment.Provenance.Provider] = comment
	}
	roadmapComments := 0
	for _, comment := range state.Comments {
		if comment.Provenance.Provider == "commandem_roadmap" {
			roadmapComments++
			thread := findThread(t, state.Threads, comment.ThreadID)
			if thread.Target.Kind != TargetCampaign && thread.Target.Kind != TargetMission {
				t.Fatalf("roadmap comment target changed: %+v", thread.Target)
			}
		}
	}
	if roadmapComments != 2 {
		t.Fatalf("roadmap comments = %d", roadmapComments)
	}
	activity := byProvider["commandem_activity"]
	if activity.Provenance.RemoteID != "commit:demo:abc/c-original" {
		t.Fatalf("activity anchor lost: %+v", activity.Provenance)
	}
	activityThread := findThread(t, state.Threads, activity.ThreadID)
	if activityThread.Target.ProjectID != "Demo" || !strings.Contains(activityThread.Target.DisplayPath, "commit:demo:abc") {
		t.Fatalf("activity target = %+v", activityThread.Target)
	}
	if len(state.Migrations) != 4 {
		t.Fatalf("migration identity ledger = %+v", state.Migrations)
	}
	var malformedStamp bool
	for _, migration := range state.Migrations {
		if migration.OriginalTimestamp == "invalid-but-preserved" {
			malformedStamp = true
		}
	}
	if !malformedStamp {
		t.Fatal("malformed original timestamp was not retained")
	}

	if err := store.RestoreMigrationBackup(report.BackupPath); err != nil {
		t.Fatal(err)
	}
	restored, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Notes)+len(restored.Threads)+len(restored.Comments)+len(restored.Migrations) != 0 {
		t.Fatalf("rollback did not restore pre-migration state: %+v", restored)
	}
}

func TestMigrateLegacyIsIdempotentAndScratchpadChangesBecomeRevisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	store := NewNativeStore(path)
	store.now = func() time.Time { return time.Date(2026, 9, 28, 3, 0, 0, 0, time.UTC) }
	input := comprehensiveLegacyInput()
	first, err := store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	second, err := store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if first.BatchID != second.BatchID || second.AlreadyMigrated != 4 || second.BackupPath != "" || string(before) != string(after) {
		t.Fatalf("idempotency first=%+v second=%+v bytes_equal=%v", first, second, string(before) == string(after))
	}

	input.Projects[0].Scratchpad.Body += "new line\n"
	input.Projects[0].Scratchpad.ModifiedAt = input.Projects[0].Scratchpad.ModifiedAt.Add(time.Hour)
	third, err := store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	if third.RevisionsAdded != 1 || third.NotesAdded != 0 || third.AlreadyMigrated != 3 {
		t.Fatalf("scratchpad update = %+v", third)
	}
	state, _, _ := store.Load()
	if len(state.Notes) != 1 || len(state.NoteRevisions) != 2 {
		t.Fatalf("revision history = %+v / %+v", state.Notes, state.NoteRevisions)
	}
	current := findRevision(t, state.NoteRevisions, state.Notes[0].CurrentRevision)
	if current.Body != input.Projects[0].Scratchpad.Body || current.ParentRevision == "" {
		t.Fatalf("new scratchpad revision = %+v", current)
	}
	var scratchMigration MigrationRecord
	for _, migration := range state.Migrations {
		if migration.SourceKind == "scratchpad" {
			scratchMigration = migration
		}
	}
	if len(scratchMigration.PriorVersions) != 1 || scratchMigration.PriorVersions[0].DestinationRevision != current.ParentRevision {
		t.Fatalf("prior scratchpad identity was not retained: %+v", scratchMigration)
	}
}

func TestPreviewLegacyPredictsApplyAndReplayWithoutWrites(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "not-created", "collaboration.json")
	store := NewNativeStore(path)
	input := comprehensiveLegacyInput()
	preview, err := store.PreviewLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	if preview.NotesAdded != 1 || preview.RevisionsAdded != 1 || preview.ThreadsAdded != 3 || preview.CommentsAdded != 3 || preview.BackupPath != "" {
		t.Fatalf("initial plan = %+v", preview)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("preview created store directory or lock: %v", err)
	}
	applied, err := store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	applied.BackupPath = ""
	if preview != applied {
		t.Fatalf("unchanged state preview=%+v apply=%+v", preview, applied)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := store.PreviewLegacy(input)
	if err != nil || replay.AlreadyMigrated != 4 || replay.NotesAdded+replay.RevisionsAdded+replay.ThreadsAdded+replay.CommentsAdded != 0 || replay.BackupPath != "" {
		t.Fatalf("replay preview=%+v err=%v", replay, err)
	}
	input.Projects[0].Scratchpad.Body += "appended scratchpad\n"
	changed, err := store.PreviewLegacy(input)
	if err != nil || changed.RevisionsAdded != 1 || changed.NotesAdded != 0 || changed.AlreadyMigrated != 3 {
		t.Fatalf("changed scratchpad preview=%+v err=%v", changed, err)
	}
	if after, _ := os.ReadFile(path); string(before) != string(after) {
		t.Fatal("replay or revision preview rewrote native state")
	}
	backups, err := filepath.Glob(path + ".migration-*.bak")
	if err != nil || len(backups) != 1 {
		t.Fatalf("previews created backups: paths=%v err=%v", backups, err)
	}
	applied, err = store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	applied.BackupPath = ""
	if changed != applied {
		t.Fatalf("unchanged revised state preview=%+v apply=%+v", changed, applied)
	}
}

func TestPreviewLegacyRefusesInvalidStateWithoutQuarantine(t *testing.T) {
	for _, fixture := range []struct {
		name, data, want string
	}{
		{"corrupt", `{"schema_version":2,"notes":[`, "decode collaboration store"},
		{"missing_schema", `{}`, "invalid collaboration store"},
		{"invalid", `{"schema_version":2,"notes":[{"id":"broken"}]}`, "invalid collaboration store"},
		{"future", `{"schema_version":99,"future_field":{"must":"survive"}}`, "newer commandem"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "collaboration.json")
			if err := os.WriteFile(path, []byte(fixture.data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewNativeStore(path).PreviewLegacy(comprehensiveLegacyInput()); err == nil || !strings.Contains(err.Error(), fixture.want) {
				t.Fatalf("preview error = %v", err)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 || entries[0].Name() != "collaboration.json" {
				t.Fatalf("preview created lock, backup, or quarantine: entries=%v err=%v", entries, err)
			}
			if after, _ := os.ReadFile(path); string(after) != fixture.data {
				t.Fatal("refused preview changed native bytes")
			}
		})
	}
}

func TestPreviewLegacyRefusesChangedImmutableIdentityWithoutPartialWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	store := NewNativeStore(path)
	input := comprehensiveLegacyInput()
	if _, err := store.MigrateLegacy(input); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	// A changed scratchpad must never be persisted by a preview that also
	// contains a conflicting immutable source.
	input.Projects[0].Scratchpad.Body += "pending revision\n"
	input.ActivityComments[0].Text = "changed under same source id"
	if _, err := store.PreviewLegacy(input); err == nil || !strings.Contains(err.Error(), "changed after migration") {
		t.Fatalf("changed identity preview error = %v", err)
	}
	if after, _ := os.ReadFile(path); string(before) != string(after) {
		t.Fatal("conflicted preview rewrote native history")
	}
	backups, err := filepath.Glob(path + ".migration-*.bak")
	if err != nil || len(backups) != 1 {
		t.Fatalf("conflicted preview created backup: paths=%v err=%v", backups, err)
	}
}

func TestMigrateLegacyRefusesChangedImmutableIdentityWithoutPartialWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	store := NewNativeStore(path)
	input := comprehensiveLegacyInput()
	if _, err := store.MigrateLegacy(input); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	input.ActivityComments[0].Text = "changed under same source id"
	if _, err := store.MigrateLegacy(input); err == nil || !strings.Contains(err.Error(), "changed after migration") {
		t.Fatalf("changed identity error = %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("failed migration partially rewrote native state")
	}
}

func TestLegacyMigrationRefusesDestinationThreadIdentityAndPrivacyDrift(t *testing.T) {
	for _, replay := range []bool{false, true} {
		for _, mutation := range []string{"target", "visibility"} {
			for _, action := range []string{"preview", "apply"} {
				name := fmt.Sprintf("replay_%t/%s/%s", replay, mutation, action)
				t.Run(name, func(t *testing.T) {
					root := t.TempDir()
					store := NewNativeStore(filepath.Join(root, "collaboration.json"))
					input := comprehensiveLegacyInput()
					plan, _, err := buildLegacyPlan(input)
					if err != nil {
						t.Fatal(err)
					}
					var plannedThread CommentThread
					for _, item := range plan {
						if item.sourceKind == "activity_comment" {
							plannedThread = *item.thread
						}
					}
					if replay {
						if _, err := store.MigrateLegacy(input); err != nil {
							t.Fatal(err)
						}
					}
					if err := store.Update(func(state *NativeState) error {
						if !replay {
							state.Threads = append(state.Threads, plannedThread)
						}
						for i := range state.Threads {
							if state.Threads[i].ID != plannedThread.ID {
								continue
							}
							if mutation == "target" {
								state.Threads[i].Target = TargetRef{Kind: TargetProject, ProjectID: "Other", ObjectID: "Other"}
							} else {
								state.Threads[i].Visibility = VisibilityShared
							}
						}
						return nil
					}); err != nil {
						t.Fatalf("adversarial native fixture must remain valid: %v", err)
					}
					before := legacyMigrationDestinationFiles(t, root)
					var report MigrationReport
					if action == "preview" {
						report, err = store.PreviewLegacy(input)
					} else {
						report, err = store.MigrateLegacy(input)
					}
					if err == nil || !strings.Contains(err.Error(), "destination thread") {
						state, _, loadErr := store.Load()
						t.Fatalf("accepted incompatible %s destination: report=%+v threads=%+v comments=%d err=%v load=%v", mutation, report, state.Threads, len(state.Comments), err, loadErr)
					}
					if after := legacyMigrationDestinationFiles(t, root); !reflect.DeepEqual(before, after) {
						t.Fatal("refused migration changed native bytes or backup files")
					}
				})
			}
		}
	}
}

func TestLegacyMigrationRefusesReplayDestinationIdentityDrift(t *testing.T) {
	for _, fixture := range []struct {
		name, want string
		mutate     func(*NativeState)
	}{
		{"comment_moved_to_other_thread", "migration destination", func(state *NativeState) {
			var otherThreadID string
			for _, thread := range state.Threads {
				if thread.Target.Kind == TargetMission {
					otherThreadID = thread.ID
				}
			}
			for i := range state.Comments {
				if state.Comments[i].Provenance.Provider == "commandem_activity" {
					state.Comments[i].ThreadID = otherThreadID
				}
			}
		}},
		{"missing_activity_rebound_to_other_comment", "migration destination", func(state *NativeState) {
			var removed, replacement CommentEntry
			for _, comment := range state.Comments {
				if comment.Provenance.Provider == "commandem_activity" {
					removed = comment
				} else {
					replacement = comment
				}
			}
			var retained []CommentEntry
			for _, comment := range state.Comments {
				if comment.ID != removed.ID {
					retained = append(retained, comment)
				}
			}
			state.Comments = retained
			var revisions []CommentRevision
			for _, revision := range state.CommentRevisions {
				if revision.CommentID != removed.ID {
					revisions = append(revisions, revision)
				}
			}
			state.CommentRevisions = revisions
			for i := range state.Migrations {
				if state.Migrations[i].SourceKind == "activity_comment" {
					state.Migrations[i].DestinationID = replacement.ID
					state.Migrations[i].DestinationRevision = replacement.Revision
				}
			}
		}},
		{"missing_scratchpad_rebound_to_other_note", "migration destination", func(state *NativeState) {
			doc, revision := validStoredNote("foreign")
			state.Notes, state.NoteRevisions = []NoteDocument{doc}, []NoteRevision{revision}
			for i := range state.Migrations {
				if state.Migrations[i].SourceKind == "scratchpad" {
					state.Migrations[i].DestinationID = doc.ID
					state.Migrations[i].DestinationRevision = revision.ID
				}
			}
		}},
		{"note_target", "destination note", func(state *NativeState) {
			state.Notes[0].Target = TargetRef{Kind: TargetProject, ProjectID: "Other", ObjectID: "Other"}
		}},
		{"note_visibility", "destination note", func(state *NativeState) {
			state.Notes[0].Visibility = VisibilityShared
		}},
		{"note_revision_owned_by_other_note", "migration destination", func(state *NativeState) {
			doc, revision := validStoredNote("foreign")
			state.Notes = append(state.Notes, doc)
			state.NoteRevisions = append(state.NoteRevisions, revision)
			for i := range state.Migrations {
				if state.Migrations[i].SourceKind == "scratchpad" {
					state.Migrations[i].DestinationRevision = revision.ID
				}
			}
		}},
	} {
		for _, action := range []string{"preview", "apply"} {
			t.Run(fixture.name+"/"+action, func(t *testing.T) {
				root := t.TempDir()
				store := NewNativeStore(filepath.Join(root, "collaboration.json"))
				input := comprehensiveLegacyInput()
				if _, err := store.MigrateLegacy(input); err != nil {
					t.Fatal(err)
				}
				if err := store.Update(func(state *NativeState) error {
					fixture.mutate(state)
					return nil
				}); err != nil {
					t.Fatalf("adversarial native fixture must remain valid: %v", err)
				}
				before := legacyMigrationDestinationFiles(t, root)
				var report MigrationReport
				var err error
				if action == "preview" {
					report, err = store.PreviewLegacy(input)
				} else {
					report, err = store.MigrateLegacy(input)
				}
				if err == nil || !strings.Contains(err.Error(), fixture.want) {
					state, _, loadErr := store.Load()
					t.Fatalf("accepted incompatible migration ledger: report=%+v notes=%d comments=%d err=%v load=%v", report, len(state.Notes), len(state.Comments), err, loadErr)
				}
				if after := legacyMigrationDestinationFiles(t, root); !reflect.DeepEqual(before, after) {
					t.Fatal("refused replay changed native bytes or backup files")
				}
			})
		}
	}
}

func TestLegacyMigrationReusesCompatibleThreadAndPreservesNativeEdits(t *testing.T) {
	root := t.TempDir()
	store := NewNativeStore(filepath.Join(root, "collaboration.json"))
	input := comprehensiveLegacyInput()
	plan, _, err := buildLegacyPlan(input)
	if err != nil {
		t.Fatal(err)
	}
	var retainedThread CommentThread
	for _, item := range plan {
		if item.sourceKind == "activity_comment" {
			retainedThread = *item.thread
		}
	}
	retainedThread.Target.DisplayPath = "Renamed display"
	retainedThread.Watchers = []AuthorRef{{Kind: AuthorHuman, ID: "watcher"}}
	retainedThread.Resolved = true
	if err := store.Update(func(state *NativeState) error {
		state.Threads = append(state.Threads, retainedThread)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := legacyMigrationDestinationFiles(t, root)
	preview, err := store.PreviewLegacy(input)
	if err != nil || preview.ThreadsAdded != 2 || preview.CommentsAdded != 3 {
		t.Fatalf("compatible destination preview=%+v err=%v", preview, err)
	}
	if after := legacyMigrationDestinationFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("compatible reuse preview changed state")
	}
	applied, err := store.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	applied.BackupPath = ""
	if applied != preview {
		t.Fatalf("compatible reuse preview=%+v apply=%+v", preview, applied)
	}
	state, _, err := store.Load()
	if err != nil || !reflect.DeepEqual(findThread(t, state.Threads, retainedThread.ID), retainedThread) {
		t.Fatalf("compatible reuse changed thread display/watchers/resolution: %v", err)
	}
	var mission CommentEntry
	for _, comment := range state.Comments {
		if findThread(t, state.Threads, comment.ThreadID).Target.Kind == TargetMission {
			mission = comment
		}
	}
	if _, err := store.EditComment(findThread(t, state.Threads, mission.ThreadID).Target, mission.ID, "native comment edit", AuthorRef{Kind: AuthorHuman, ID: "owner"}); err != nil {
		t.Fatal(err)
	}
	nativeRevisionID := "native-note-edit"
	if err := store.Update(func(state *NativeState) error {
		parent := state.Notes[0].CurrentRevision
		revision := state.NoteRevisions[0]
		revision.ID, revision.ParentRevision = nativeRevisionID, parent
		revision.Body, revision.BodyHash = "native note edit", digestString("native note edit")
		state.NoteRevisions = append(state.NoteRevisions, revision)
		state.Notes[0].CurrentRevision = revision.ID
		state.Notes[0].Title = "Renamed Note"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before = legacyMigrationDestinationFiles(t, root)
	for _, action := range []string{"preview", "apply"} {
		var report MigrationReport
		if action == "preview" {
			report, err = store.PreviewLegacy(input)
		} else {
			report, err = store.MigrateLegacy(input)
		}
		if err != nil || report.AlreadyMigrated != 4 || report.BackupPath != "" || report.NotesAdded+report.RevisionsAdded+report.ThreadsAdded+report.CommentsAdded != 0 {
			t.Fatalf("native-edit %s replay=%+v err=%v", action, report, err)
		}
	}
	if after := legacyMigrationDestinationFiles(t, root); !reflect.DeepEqual(before, after) {
		t.Fatal("ledger replay rewrote native edits")
	}
	input.Projects[0].Scratchpad.Body += "new scratchpad source\n"
	if report, err := store.MigrateLegacy(input); err != nil || report.RevisionsAdded != 1 || report.AlreadyMigrated != 3 {
		t.Fatalf("scratchpad append after native edit=%+v err=%v", report, err)
	}
	state, _, err = store.Load()
	if err != nil {
		t.Fatal(err)
	}
	current := findRevision(t, state.NoteRevisions, state.Notes[0].CurrentRevision)
	if current.ParentRevision != nativeRevisionID || findRevision(t, state.NoteRevisions, nativeRevisionID).Body != "native note edit" {
		t.Fatal("scratchpad append lost the native Note branch")
	}
	comment, found := findComment(state.Comments, mission.ID)
	if !found || comment.Body != "native comment edit" {
		t.Fatal("scratchpad import lost the native Comment edit")
	}
}

func TestLegacyMigrationReplaysHistoricalRoadmapThreads(t *testing.T) {
	for _, stage := range []string{"schema_v1", "promoted_v2", "native_sibling"} {
		for _, action := range []string{"preview", "apply"} {
			t.Run(stage+"/"+action, func(t *testing.T) {
				root := t.TempDir()
				store, input := historicalRoadmapMigrationFixture(t, root)
				switch stage {
				case "promoted_v2":
					if err := store.Update(func(state *NativeState) error {
						state.Threads[0].Resolved = true
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				case "native_sibling":
					target := TargetRef{Kind: TargetMission, ProjectID: input.Projects[0].ProjectID, ObjectID: input.Projects[0].Missions[0].ObjectID}
					thread, err := store.EnsureThread(target, VisibilityProject)
					if err != nil || thread.Visibility != VisibilityProject {
						t.Fatalf("native sibling=%+v err=%v", thread, err)
					}
				}
				if stage != "schema_v1" {
					state, _, err := store.Load()
					if err != nil || state.SchemaVersion != NativeStoreSchemaVersion || len(state.CommentRevisions) != 0 {
						t.Fatalf("promoted historical fixture=%+v err=%v", state, err)
					}
				}
				before := legacyMigrationDestinationFiles(t, root)
				var report MigrationReport
				var err error
				if action == "preview" {
					report, err = store.PreviewLegacy(input)
				} else {
					report, err = store.MigrateLegacy(input)
				}
				if err != nil || report.AlreadyMigrated != 4 || report.BackupPath != "" || report.NotesAdded+report.RevisionsAdded+report.ThreadsAdded+report.CommentsAdded != 0 {
					t.Fatalf("historical %s replay=%+v err=%v", action, report, err)
				}
				if after := legacyMigrationDestinationFiles(t, root); !reflect.DeepEqual(before, after) {
					t.Fatal("historical replay changed native bytes or backup files")
				}
			})
		}
	}
}

func TestLegacyMigrationRejectsHistoricalRoadmapThreadDrift(t *testing.T) {
	for _, mutation := range []string{"target", "visibility", "foreign_same_target_thread"} {
		for _, action := range []string{"preview", "apply"} {
			t.Run(mutation+"/"+action, func(t *testing.T) {
				root := t.TempDir()
				store, input := historicalRoadmapMigrationFixture(t, root)
				state, _, err := store.Load()
				if err != nil {
					t.Fatal(err)
				}
				for i := range state.Threads {
					thread := &state.Threads[i]
					if thread.Target.Kind != TargetCampaign {
						continue
					}
					switch mutation {
					case "target":
						thread.Target.ObjectID = "other-campaign"
					case "visibility":
						thread.Visibility = VisibilityShared
					case "foreign_same_target_thread":
						for j := range state.Comments {
							if state.Comments[j].ThreadID == thread.ID {
								state.Comments[j].ThreadID = "foreign-private-thread"
							}
						}
						thread.ID = "foreign-private-thread"
					}
				}
				if err := ValidateNativeState(state); err != nil {
					t.Fatalf("historical drift fixture must remain valid: %v", err)
				}
				if err := store.writeUnlocked(state); err != nil {
					t.Fatal(err)
				}
				before := legacyMigrationDestinationFiles(t, root)
				var report MigrationReport
				if action == "preview" {
					report, err = store.PreviewLegacy(input)
				} else {
					report, err = store.MigrateLegacy(input)
				}
				if err == nil || !strings.Contains(err.Error(), "destination") {
					t.Fatalf("accepted historical %s drift: report=%+v err=%v", mutation, report, err)
				}
				if after := legacyMigrationDestinationFiles(t, root); !reflect.DeepEqual(before, after) {
					t.Fatal("refused historical replay changed native bytes or backup files")
				}
			})
		}
	}
}

func historicalRoadmapMigrationFixture(t *testing.T, root string) (*NativeStore, LegacyInput) {
	t.Helper()
	store := NewNativeStore(filepath.Join(root, "collaboration.json"))
	input := comprehensiveLegacyInput()
	if _, err := store.MigrateLegacy(input); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	// The v1 migrator used the source kind, not the later "native/" target
	// identity, for roadmap thread IDs and stored no Comment revision history.
	state.SchemaVersion, state.CommentRevisions = 1, nil
	for i := range state.Threads {
		thread := &state.Threads[i]
		var sourceKind string
		switch thread.Target.Kind {
		case TargetCampaign:
			sourceKind = "campaign_comment"
		case TargetMission:
			sourceKind = "mission_comment"
		default:
			continue
		}
		historicalID := stableID("thread", sourceKind+"/"+thread.Target.ProjectID+"/"+thread.Target.ObjectID)
		if historicalID == thread.ID {
			t.Fatal("historical thread fixture must differ from the current planned ID")
		}
		for j := range state.Comments {
			if state.Comments[j].ThreadID == thread.ID {
				state.Comments[j].ThreadID = historicalID
			}
		}
		thread.ID = historicalID
	}
	if err := ValidateNativeState(state); err != nil {
		t.Fatalf("historical native fixture must remain valid: %v", err)
	}
	if err := store.writeUnlocked(state); err != nil {
		t.Fatal(err)
	}
	return store, input
}

func legacyMigrationDestinationFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = string(data)
	}
	return files
}

func TestNativeStoreQuarantinesCorruptionAndSelfHeals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	corrupt := []byte(`{"schema_version":1,"notes":[`)
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewNativeStore(path)
	state, report, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if state.SchemaVersion != NativeStoreSchemaVersion || report.QuarantinedPath != path+".corrupt" {
		t.Fatalf("load result state=%+v report=%+v", state, report)
	}
	if got, _ := os.ReadFile(report.QuarantinedPath); string(got) != string(corrupt) {
		t.Fatal("quarantine did not preserve original bytes")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("corrupt source remains at live path: %v", err)
	}
	if err := store.Update(func(*NativeState) error { return nil }); err != nil {
		t.Fatal(err)
	}
	assertMode(t, path, 0o600)
}

func TestNativeStoreReadsButRefusesToRewriteFutureSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	future := []byte(`{"schema_version":99,"future_field":{"must":"survive"}}` + "\n")
	if err := os.WriteFile(path, future, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewNativeStore(path)
	state, report, err := store.Load()
	if err != nil || state.SchemaVersion != 99 || report.QuarantinedPath != "" {
		t.Fatalf("future read state=%+v report=%+v err=%v", state, report, err)
	}
	if err := store.Update(func(*NativeState) error { return nil }); err == nil || !strings.Contains(err.Error(), "newer commandem") {
		t.Fatalf("future update error = %v", err)
	}
	if _, err := store.MigrateLegacy(comprehensiveLegacyInput()); err == nil || !strings.Contains(err.Error(), "newer commandem") {
		t.Fatalf("future migration error = %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(future) {
		t.Fatal("future-schema bytes were changed")
	}
}

func TestNativeStoreConcurrentUpdatesDoNotLoseRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.json")
	store := NewNativeStore(path)
	const writers = 20
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- store.Update(func(state *NativeState) error {
				doc, revision := validStoredNote(string(rune('a' + i)))
				state.Notes = append(state.Notes, doc)
				state.NoteRevisions = append(state.NoteRevisions, revision)
				return nil
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Notes) != writers || len(state.NoteRevisions) != writers {
		t.Fatalf("lost concurrent update: notes=%d revisions=%d", len(state.Notes), len(state.NoteRevisions))
	}
}

func TestValidateNativeStateRejectsHashDanglingAndCycles(t *testing.T) {
	doc, revision := validStoredNote("one")
	state := NativeState{SchemaVersion: NativeStoreSchemaVersion, Notes: []NoteDocument{doc}, NoteRevisions: []NoteRevision{revision}}
	bad := cloneNativeState(state)
	bad.NoteRevisions[0].BodyHash = digestString("other")
	if err := ValidateNativeState(bad); err == nil || !strings.Contains(err.Error(), "body hash mismatch") {
		t.Fatalf("hash error = %v", err)
	}
	bad = cloneNativeState(state)
	bad.NoteRevisions[0].ParentRevision = "missing"
	if err := ValidateNativeState(bad); err == nil || !strings.Contains(err.Error(), "missing or foreign") {
		t.Fatalf("dangling error = %v", err)
	}
	bad = cloneNativeState(state)
	bad.NoteRevisions[0].ParentRevision = bad.NoteRevisions[0].ID
	if err := ValidateNativeState(bad); err == nil || !strings.Contains(err.Error(), "revision cycle") {
		t.Fatalf("cycle error = %v", err)
	}

	thread := CommentThread{ID: "thread", Target: doc.Target, Visibility: VisibilityPrivate}
	comment := CommentEntry{ID: "comment", ThreadID: "thread", ParentID: "comment", Revision: "r1", Body: "body", Author: doc.CreatedBy, CreatedAt: doc.CreatedAt, Provenance: Provenance{Origin: OriginLocal}}
	bad = NativeState{SchemaVersion: NativeStoreSchemaVersion, Threads: []CommentThread{thread}, Comments: []CommentEntry{comment}}
	if err := ValidateNativeState(bad); err == nil || !strings.Contains(err.Error(), "reply cycle") {
		t.Fatalf("reply cycle error = %v", err)
	}
}

func TestLegacyMigrationDeterministicAcrossInputOrder(t *testing.T) {
	input := comprehensiveLegacyInput()
	reversed := comprehensiveLegacyInput()
	sort.Slice(reversed.ActivityComments, func(i, j int) bool { return i > j })
	for i, j := 0, len(reversed.Projects)-1; i < j; i, j = i+1, j-1 {
		reversed.Projects[i], reversed.Projects[j] = reversed.Projects[j], reversed.Projects[i]
	}
	fixed := time.Date(2026, 9, 28, 4, 0, 0, 0, time.UTC)
	one := NewNativeStore(filepath.Join(t.TempDir(), "one.json"))
	two := NewNativeStore(filepath.Join(t.TempDir(), "two.json"))
	one.now = func() time.Time { return fixed }
	two.now = func() time.Time { return fixed }
	r1, err := one.MigrateLegacy(input)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := two.MigrateLegacy(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if r1.BatchID != r2.BatchID {
		t.Fatalf("batch ids differ: %s / %s", r1.BatchID, r2.BatchID)
	}
	s1, _, _ := one.Load()
	s2, _, _ := two.Load()
	if !reflect.DeepEqual(s1, s2) {
		a, _ := json.MarshalIndent(s1, "", "  ")
		b, _ := json.MarshalIndent(s2, "", "  ")
		t.Fatalf("migration changed with input order:\n%s\n---\n%s", a, b)
	}
}

func comprehensiveLegacyInput() LegacyInput {
	return LegacyInput{
		Projects: []LegacyProject{{
			ProjectID: "Demo", ProjectName: "Demo",
			Scratchpad: &LegacyScratchpad{SourcePath: "/legacy/demo.md", Body: "- [2026-09-01 12:03] keep exact\n\nraw line\n", ModifiedAt: time.Date(2026, 9, 1, 12, 3, 0, 0, time.UTC)},
			Campaigns:  []LegacyCampaign{{ObjectID: "legacy-campaign", DisplayPath: "Demo / Release", Comments: []LegacyComment{{SourceID: "campaign-comment-1", Text: "campaign context", Timestamp: "invalid-but-preserved"}}}},
			Missions:   []LegacyMission{{ObjectID: "m-deadbeef", DisplayPath: "Demo / Audit", Comments: []LegacyComment{{SourceID: "mission-comment-1", Text: "mission context", Timestamp: "2026-09-27T11:00:00Z"}}}},
		}},
		ActivityComments: []LegacyActivityComment{{ID: "c-original", EventID: "commit:demo:abc", ProjectID: "Demo", Text: "activity context", Timestamp: time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)}},
	}
}

func validStoredNote(suffix string) (NoteDocument, NoteRevision) {
	created := time.Date(2026, 9, 28, 1, 0, 0, 0, time.UTC)
	author := AuthorRef{Kind: AuthorHuman, ID: "owner"}
	target := TargetRef{Kind: TargetProject, ProjectID: "project-" + suffix, ObjectID: "project-" + suffix}
	body := "body-" + suffix
	revision := NoteRevision{ID: "revision-" + suffix, DocumentID: "note-" + suffix, Body: body, BodyHash: digestString(body), Author: author, CreatedAt: created, Provenance: Provenance{Origin: OriginLocal}}
	doc := NoteDocument{ID: revision.DocumentID, Target: target, CurrentRevision: revision.ID, Visibility: VisibilityPrivate, CreatedBy: author, CreatedAt: created}
	return doc, revision
}

func findThread(t *testing.T, threads []CommentThread, id string) CommentThread {
	t.Helper()
	for _, thread := range threads {
		if thread.ID == id {
			return thread
		}
	}
	t.Fatalf("missing thread %q", id)
	return CommentThread{}
}

func findRevision(t *testing.T, revisions []NoteRevision, id string) NoteRevision {
	t.Helper()
	for _, revision := range revisions {
		if revision.ID == id {
			return revision
		}
	}
	t.Fatalf("missing revision %q", id)
	return NoteRevision{}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %04o, want %04o", path, got, want)
	}
}
