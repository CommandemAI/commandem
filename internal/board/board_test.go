package board

import (
	"testing"
	"time"
)

// withClock installs a deterministic, monotonically advancing clock so posted
// ids/timestamps are stable and ordered within a test.
func withClock(t *testing.T) {
	t.Helper()
	base := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	var tick int
	old := now
	now = func() time.Time {
		tick++
		return base.Add(time.Duration(tick) * time.Second)
	}
	t.Cleanup(func() { now = old })
}

func mustPost(t *testing.T, s *Store, from, to, body string) Message {
	t.Helper()
	m, err := s.Post(Message{From: from, To: to, Body: body})
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	return m
}

func TestPostAndThreadRouting(t *testing.T) {
	withClock(t)
	s, err := OpenIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	mustPost(t, s, "alpha", "beta", "the checker API changed")
	mustPost(t, s, "", ToAll, "fleet freeze this afternoon") // owner broadcast
	mustPost(t, s, "gamma", "beta", "need your schema")

	// beta's thread: both direct messages + the broadcast (3), newest first.
	thread, err := s.For("beta", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(thread) != 3 {
		t.Fatalf("beta thread = %d, want 3", len(thread))
	}
	if thread[0].Body != "need your schema" {
		t.Errorf("newest-first broken: got %q", thread[0].Body)
	}

	// alpha's thread: its own sent message + the broadcast (2), not gamma->beta.
	if got, _ := s.For("alpha", 0); len(got) != 2 {
		t.Fatalf("alpha thread = %d, want 2 (own + broadcast)", len(got))
	}

	// A project uninvolved sees only the broadcast.
	if got, _ := s.For("delta", 0); len(got) != 1 || got[0].To != ToAll {
		t.Fatalf("delta thread should be the broadcast only, got %+v", got)
	}
}

func TestUnreadExcludesOwnPostsAndTracksRead(t *testing.T) {
	withClock(t)
	s, _ := OpenIn(t.TempDir())

	mustPost(t, s, "alpha", "beta", "one")
	own := mustPost(t, s, "beta", "alpha", "beta's own reply")
	third := mustPost(t, s, "", ToAll, "broadcast")

	// beta's unread: "one" + broadcast, NOT its own reply.
	un, err := s.Unread("beta")
	if err != nil {
		t.Fatal(err)
	}
	if len(un) != 2 {
		t.Fatalf("beta unread = %d, want 2", len(un))
	}
	for _, m := range un {
		if m.ID == own.ID {
			t.Fatal("unread must exclude the reader's own posts")
		}
	}

	// Mark the broadcast read; beta's unread drops to 1.
	if err := s.MarkRead(third.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.UnreadCount("beta"); n != 1 {
		t.Fatalf("after mark-read, beta unread = %d, want 1", n)
	}

	// The read flag is reflected on List, not just filtered out.
	all, _ := s.List(0)
	var sawReadBroadcast bool
	for _, m := range all {
		if m.ID == third.ID && m.Read {
			sawReadBroadcast = true
		}
	}
	if !sawReadBroadcast {
		t.Error("MarkRead not reflected in List().Read")
	}
}

func TestUnreadCountsForExpandsBroadcastsAndExcludesOwnPosts(t *testing.T) {
	withClock(t)
	s, _ := OpenIn(t.TempDir())
	projects := []string{"alpha", "beta", "gamma"}

	mustPost(t, s, "alpha", "beta", "direct to beta")   // beta +1
	mustPost(t, s, "gamma", "beta", "also to beta")     // beta +1
	bc := mustPost(t, s, "alpha", ToAll, "broadcast")   // beta +1, gamma +1 (not alpha)
	mustPost(t, s, "alpha", "gamma", "direct to gamma") // gamma +1

	counts, err := s.UnreadCountsFor(projects)
	if err != nil {
		t.Fatal(err)
	}
	if counts["beta"] != 3 {
		t.Errorf("beta unread = %d, want 3 (2 direct + 1 broadcast)", counts["beta"])
	}
	if counts["gamma"] != 2 {
		t.Errorf("gamma unread = %d, want 2 (1 direct + 1 broadcast)", counts["gamma"])
	}
	if counts["alpha"] != 0 {
		t.Errorf("alpha unread = %d, want 0 (its own broadcast doesn't count)", counts["alpha"])
	}

	// Reading the broadcast (marking it read) drops beta and gamma by one each.
	if err := s.MarkRead(bc.ID); err != nil {
		t.Fatal(err)
	}
	counts, _ = s.UnreadCountsFor(projects)
	if counts["beta"] != 2 || counts["gamma"] != 1 {
		t.Errorf("after reading broadcast: beta=%d gamma=%d, want 2 and 1", counts["beta"], counts["gamma"])
	}
}

func TestPostValidation(t *testing.T) {
	s, _ := OpenIn(t.TempDir())
	if _, err := s.Post(Message{To: "beta"}); err == nil {
		t.Error("empty body must error")
	}
	if _, err := s.Post(Message{Body: "hi"}); err == nil {
		t.Error("empty recipient must error")
	}
	if _, err := s.Post(Message{To: "beta", Body: "hi", Kind: "bogus"}); err == nil {
		t.Error("unknown kind must error")
	}
	// Default kind is note.
	m, err := s.Post(Message{To: "beta", Body: "hi"})
	if err != nil || m.Kind != KindNote {
		t.Fatalf("default kind: %v kind=%q", err, m.Kind)
	}
}

func TestListCapAndPersistence(t *testing.T) {
	withClock(t)
	dir := t.TempDir()
	s, _ := OpenIn(dir)
	for i := 0; i < 5; i++ {
		mustPost(t, s, "alpha", "beta", "msg")
	}
	if got, _ := s.List(2); len(got) != 2 {
		t.Fatalf("cap n=2 => %d", len(got))
	}
	// Reopen: the log persists across Store instances.
	s2, _ := OpenIn(dir)
	if got, _ := s2.List(0); len(got) != 5 {
		t.Fatalf("persistence: reopened board has %d, want 5", len(got))
	}
}
