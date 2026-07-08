package activity

import (
	"testing"
	"time"
)

// TestCommentStoreRoundTrip covers add -> group-by-event -> recent, plus the
// empty-text guard, in an isolated HOME.
func TestCommentStoreRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if _, err := AddComment("commit:demo:abc", "demo", "  "); err == nil {
		t.Error("empty text should be rejected")
	}
	if _, err := AddComment("", "demo", "hi"); err == nil {
		t.Error("empty event id should be rejected")
	}

	if _, err := AddComment("commit:demo:abc", "demo", "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComment("commit:demo:abc", "demo", "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddComment("run:demo:xyz", "demo", "on a run"); err != nil {
		t.Fatal(err)
	}

	byEvent, err := Comments()
	if err != nil {
		t.Fatal(err)
	}
	if len(byEvent["commit:demo:abc"]) != 2 {
		t.Errorf("expected 2 comments on the commit, got %d", len(byEvent["commit:demo:abc"]))
	}
	if len(byEvent["run:demo:xyz"]) != 1 {
		t.Errorf("expected 1 comment on the run, got %d", len(byEvent["run:demo:xyz"]))
	}

	recent, _ := RecentComments(10)
	if len(recent) != 3 {
		t.Fatalf("expected 3 recent, got %d", len(recent))
	}
	for i := 1; i < len(recent); i++ {
		if recent[i-1].TS.Before(recent[i].TS) {
			t.Error("RecentComments must be newest-first")
		}
	}
}

// TestAttachComments proves a comment folds onto the matching feed event by its
// stable id (the app renders these under each item).
func TestAttachComments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := AddComment("commit:demo:abc", "demo", "look here"); err != nil {
		t.Fatal(err)
	}
	events := []Event{
		{ID: "commit:demo:abc", Kind: KindCommit, Project: "demo", TS: time.Now()},
		{ID: "commit:demo:zzz", Kind: KindCommit, Project: "demo", TS: time.Now()},
	}
	attachComments(events)
	if len(events[0].Comments) != 1 || events[0].Comments[0].Text != "look here" {
		t.Errorf("comment did not attach to its event: %+v", events[0].Comments)
	}
	if len(events[1].Comments) != 0 {
		t.Errorf("unrelated event should have no comments, got %d", len(events[1].Comments))
	}
}
