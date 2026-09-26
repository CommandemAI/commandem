package capbroker

import (
	"strings"
	"testing"
	"time"
)

func TestPendingRequestBindsExactArgvAndSingleUseCard(t *testing.T) {
	now := time.Date(2026, 9, 26, 5, 30, 0, 0, time.UTC)
	argv := []string{"git", "push", "origin", "main"}
	p, err := NewPendingRequest("run-1", "Commandem", t.TempDir(), argv, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || len(p.ArgvHash) != 64 || !p.MatchesRetry(argv, now.Add(time.Second)) {
		t.Fatalf("pending identity/retry = %+v", p)
	}
	if p.MatchesRetry([]string{"git", "push", "origin", "release"}, now.Add(time.Second)) {
		t.Fatal("a different argv matched the pending request")
	}
	card, err := p.Card(now.Add(10 * time.Second))
	if err != nil || card.Uses != 1 || card.RunID != "run-1" || card.Pattern != strings.Join(argv, "\x00") || card.TTL != 50*time.Second {
		t.Fatalf("card = %+v, %v", card, err)
	}
	if !strings.Contains(card.Provenance, p.ID) {
		t.Fatalf("card lost pending identity: %+v", card)
	}
}

func TestPendingRequestExpiresAndRefusesUnbrokerableCommands(t *testing.T) {
	now := time.Now().UTC()
	p, err := NewPendingRequest("run-1", "Commandem", t.TempDir(), []string{"git", "push", "origin", "main"}, now, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Expired(now.Add(time.Second)) || p.MatchesRetry(p.Argv, now.Add(time.Second)) {
		t.Fatal("expired request remained retryable")
	}
	if _, err := p.Card(now.Add(time.Second)); err == nil {
		t.Fatal("expired request produced a card")
	}
	for _, argv := range [][]string{
		{"sh", "-c", "git push origin main"},
		{"git", "-c", "credential.helper=evil", "push"},
		{"git", "push", "origin", "*"},
	} {
		if _, err := NewPendingRequest("run-1", "Commandem", t.TempDir(), argv, now, time.Minute); err == nil {
			t.Fatalf("unsafe argv was pageable: %v", argv)
		}
	}
}

func TestPendingRequestIDIsStableOnlyWithinRunAndExactArgv(t *testing.T) {
	now := time.Now().UTC()
	dir := t.TempDir()
	a, _ := NewPendingRequest("run-a", "Commandem", dir, []string{"git", "push", "origin", "main"}, now, time.Minute)
	b, _ := NewPendingRequest("run-a", "Commandem", dir, []string{"git", "push", "origin", "main"}, now.Add(time.Second), time.Minute)
	c, _ := NewPendingRequest("run-b", "Commandem", dir, []string{"git", "push", "origin", "main"}, now, time.Minute)
	if a.ID != b.ID || a.ID == c.ID {
		t.Fatalf("ids a=%q b=%q c=%q", a.ID, b.ID, c.ID)
	}
}
