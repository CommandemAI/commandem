package writewindow

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTokenizedHoldRefusesLegacyRelease(t *testing.T) {
	s := New(t.TempDir())
	now := time.Date(2026, 12, 2, 22, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	// The digest, when present, fences a hold even if the legacy schema
	// number was retained. Production acquisitions also stamp the new schema
	// so an old writer that ignores the digest cannot clear their holds.
	doc := []byte(fmt.Sprintf(`{"schema_version":2,"project":"fixture","state":"held","reason":"landing","expires_at":"2026-12-02T22:01:00Z","hold_token_sha256":"%x"}`, sha256.Sum256([]byte("synthetic token"))))
	path, err := s.path("fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, doc, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Release("fixture", "legacy cleanup"); err == nil || got.State != Held {
		t.Errorf("legacy release of active tokenized hold = %+v, %v; want a refusal", got, err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != string(doc) {
		t.Fatalf("legacy release changed tokenized lease: %v", err)
	}
}

// Mission m-004f079c Stage 4: a release by a lane that does not hold the
// tokenized lease (no token, a wrong token, another lane's well-formed token)
// leaves the stored hold byte-for-byte unchanged, not merely "still held".
func TestNonHolderReleaseLeavesTokenizedHoldBytesUnchanged(t *testing.T) {
	s := New(t.TempDir())
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if _, _, err := s.HoldTokenized("fixture", "landing", HoldOptions{HolderSession: "holder-lane", TTL: time.Hour}); err != nil {
		t.Fatal(err)
	}
	path, err := s.path("fixture")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Another lane's own, valid, active hold on a different project: its token
	// is well formed but fences a different lease.
	_, otherToken, err := s.HoldTokenized("other-project", "their hold", HoldOptions{HolderSession: "other-lane", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for name, release := range map[string]func() (Lease, error){
		"no token":     func() (Lease, error) { return s.Release("fixture", "non-holder cleanup") },
		"wrong token":  func() (Lease, error) { return s.ReleaseTokenized("fixture", "x", strings.Repeat("a", 64)) },
		"other lane's": func() (Lease, error) { return s.ReleaseTokenized("fixture", "x", otherToken) },
		"malformed":    func() (Lease, error) { return s.ReleaseTokenized("fixture", "x", "short") },
	} {
		if got, err := release(); err == nil {
			t.Fatalf("%s: a non-holder release succeeded: %+v", name, got)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatalf("%s: the active tokenized hold changed (err=%v)\nbefore %s\nafter  %s", name, err, before, after)
		}
	}
}
