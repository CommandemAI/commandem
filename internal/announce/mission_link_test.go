//go:build darwin || linux

package announce

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMissionNotePublicationAndRollback(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	created := time.Date(2026, 1, 1, 0, 0, 0, 123456789, time.UTC)
	note := Record{ID: "mission-note-rollback", Project: "Fixture", Message: "private fixture",
		CreatedAt: created, To: "codex@22222222-2222-4222-8222-222222222222"}
	ref := "Fixture@m-0000feed"
	metadata := filepath.Join(root, missionLinkDir, note.ID+".json")
	if err := Write(note); err != nil {
		t.Fatal(err)
	}
	if err := WriteMissionNote(note, ref); err == nil {
		t.Fatal("linked staging retrofitted a pre-existing unlinked note")
	}
	if _, err := os.Stat(metadata); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("collision created a Mission link: %v", err)
	}
	if err := os.Remove(recordPath(note.ID)); err != nil {
		t.Fatal(err)
	}

	failed := errors.New("stage fault")
	if err := writeMissionNote(note, ref, func(Record) error {
		if _, err := os.Stat(metadata); err != nil {
			t.Fatalf("stage writer cannot see the committed link: %v", err)
		}
		if _, err := LookupReceipt(note.ID, created); !errors.Is(err, ErrReceiptNotFound) {
			t.Fatalf("a detached link became a note: %v", err)
		}
		return failed
	}); !errors.Is(err, failed) {
		t.Fatalf("stage fault not returned: %v", err)
	}
	if _, err := os.Stat(metadata); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stage fault left metadata behind: %v", err)
	}
	if err := WriteMissionNote(note, ref); err != nil {
		t.Fatal(err)
	}
	if err := WriteMissionNote(note, "Fixture@m-00000001"); err == nil {
		t.Fatal("a second stage replaced the linked Mission")
	}
	view, err := LookupReceipt(note.ID, created)
	if err != nil || view.MissionRef != ref || !view.StagedAt.Equal(created) {
		t.Fatalf("linked note after duplicate stage: %+v, %v", view, err)
	}
}

func TestMissionNoteConcurrentDuplicatePreservesWinner(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	note := Record{ID: "mission-note-concurrent", Project: "Fixture", Message: "private fixture",
		CreatedAt: time.Now().UTC(), To: "codex@22222222-2222-4222-8222-222222222222"}

	type result struct {
		ref string
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, ref := range []string{"Fixture@m-00000001", "Fixture@m-00000002"} {
		go func() {
			<-start
			results <- result{ref: ref, err: WriteMissionNote(note, ref)}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || b.err == nil {
		t.Fatalf("want one successful stage, got %+v and %+v", a, b)
	}
	view, err := LookupReceipt(note.ID, note.CreatedAt)
	if err != nil || view.MissionRef != a.ref {
		t.Fatalf("want winner %q, got %+v, %v", a.ref, view, err)
	}
}
