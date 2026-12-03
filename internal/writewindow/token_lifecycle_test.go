package writewindow

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestTokenReleaseMatchesOneActiveLease(t *testing.T) {
	s := New(t.TempDir())
	now := time.Date(2026, 12, 2, 22, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	options := HoldOptions{HolderSession: "shared-session", TTL: time.Minute}
	first, token, err := s.HoldTokenized("fixture", "first hold", options)
	if err != nil || len(token) != 64 || first.State != Held {
		t.Fatalf("first hold failed: state=%s tokenLen=%d err=%v", first.State, len(token), err)
	}
	path, err := s.path("fixture")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), token) || !strings.Contains(string(data), `"schema_version":3`) {
		t.Fatalf("the stored hold must fence old writers and omit the raw token: %v", err)
	}
	now = now.Add(time.Minute)
	if got, err := s.Check("fixture"); err != nil || !got.Expired {
		t.Fatalf("abandoned hold must lapse: %+v, %v", got, err)
	}
	if _, err := s.ReleaseTokenized("fixture", "late cleanup", token); err == nil {
		t.Fatal("expired token succeeded")
	}
	second, nextToken, err := s.HoldTokenized("fixture", "replacement hold", options)
	if err != nil || token == nextToken || len(nextToken) != 64 {
		t.Fatalf("replacement must issue an independent token: err=%v", err)
	}

	for _, refusal := range []struct {
		name    string
		release func() (Lease, error)
	}{
		{"legacy", func() (Lease, error) { return s.Release("fixture", "legacy cleanup") }},
		{"stale", func() (Lease, error) { return s.ReleaseTokenized("fixture", "stale cleanup", token) }},
		{"wrong", func() (Lease, error) {
			return s.ReleaseTokenized("fixture", "wrong cleanup", strings.Repeat("f", 64))
		}},
	} {
		t.Run(refusal.name, func(t *testing.T) {
			if _, err := refusal.release(); err == nil {
				t.Fatal("release unexpectedly succeeded")
			}
			if got, err := s.Read("fixture"); err != nil || got != second {
				t.Fatalf("refusal changed the replacement hold: state=%s err=%v", got.State, err)
			}
		})
	}
	if got, err := s.ReleaseTokenized("fixture", "correct cleanup", nextToken); err != nil || got.State != Released {
		t.Fatalf("matching active token failed: state=%s err=%v", got.State, err)
	}
}
