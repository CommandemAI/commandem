package writewindow

import (
	"crypto/sha256"
	"fmt"
	"os"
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
