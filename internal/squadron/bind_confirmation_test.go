package squadron

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestCoordinatorConfirmationRejectsChangedTargetAndBoard(t *testing.T) {
	st := OpenAt(t.TempDir())
	board := New("Coordinator confirmation fixture", "Fixture", time.Now())
	if err := st.Create(board); err != nil {
		t.Fatal(err)
	}
	target := CoordinatorBindTarget{MemberID: "member-one", LaneKey: "fixture|lane-one"}
	_, hash, err := st.PreviewCoordinatorBind(board.ID, target)
	if err != nil {
		t.Fatal(err)
	}
	attempted := false
	apply := func(*Squadron) error { attempted = true; return nil }
	for _, other := range []CoordinatorBindTarget{
		{MemberID: "member-two", LaneKey: target.LaneKey},
		{MemberID: target.MemberID, LaneKey: "fixture|lane-two"},
	} {
		if err := st.ConfirmCoordinatorBind(board.ID, other, hash, apply); !errors.Is(err, ErrBindConfirmationStale) {
			t.Fatalf("changed target returned %v, want stale confirmation", err)
		}
	}
	if attempted {
		t.Fatal("an altered target reached the mutation")
	}
	if err := st.Update(board.ID, func(s *Squadron) error {
		s.Title = "Updated after preview"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmCoordinatorBind(board.ID, target, hash, apply); !errors.Is(err, ErrBindConfirmationStale) {
		t.Fatalf("changed board returned %v, want stale confirmation", err)
	}
	if attempted {
		t.Fatal("an altered board reached the mutation")
	}
	_, hash, err = st.PreviewCoordinatorBind(board.ID, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmCoordinatorBind(board.ID, target, hash, func(s *Squadron) error {
		s.Title = "Bound after fresh preview"
		return nil
	}); err != nil {
		t.Fatalf("fresh confirmation: %v", err)
	}
	if err := st.ConfirmCoordinatorBind(board.ID, target, hash, apply); !errors.Is(err, ErrBindConfirmationStale) {
		t.Fatalf("replayed confirmation returned %v, want stale confirmation", err)
	}
	if attempted {
		t.Fatal("replayed confirmation reached the mutation")
	}
}

func TestCoordinatorBindPreviewDoesNotRewriteLegacyRecord(t *testing.T) {
	st := OpenAt(t.TempDir())
	board := New("Legacy fixture", "Fixture", time.Now())
	path, err := st.path(board.ID)
	if err != nil {
		t.Fatal(err)
	}
	prior := []byte(fmt.Sprintf(`{"id":%q,"title":"Legacy fixture","project":"Fixture","schema_version":3,"unknown":{"value":7}}`, board.ID))
	if err := os.WriteFile(path, prior, 0o600); err != nil {
		t.Fatal(err)
	}
	preview, digest, err := st.PreviewCoordinatorBind(board.ID, CoordinatorBindTarget{MemberID: "one", LaneKey: "fixture|one"})
	if err != nil || preview.Title != "Legacy fixture" || len(digest) != 64 {
		t.Fatalf("preview = %+v, digest = %q, err = %v", preview, digest, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(prior, after) {
		t.Fatalf("preview rewrote legacy bytes: %s, err = %v", after, err)
	}
}
