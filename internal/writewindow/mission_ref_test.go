package writewindow

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestReleasePreservesStoredMissionRef(t *testing.T) {
	s := New(t.TempDir())
	start := time.Date(2026, 12, 2, 22, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return start }
	// Preserve the durable link even if a previous writer stored it with
	// the legacy envelope. New linked acquisitions also fence old writers.
	path := writeFixture(t, s, []byte(`{
		"schema_version": 2, "project": "Alpha", "state": "held", "reason": "linked hold",
		"mission_ref": "Alpha@m-1234abcd", "expires_at": "2026-12-02T22:01:00Z"
	}`))
	if _, err := s.Release("Alpha", "linked release"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Ref    string `json:"mission_ref"`
		Schema int    `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Ref != "Alpha@m-1234abcd" || got.Schema != 4 {
		t.Fatalf("release discarded or failed to fence the stored Mission ref: %+v, %v", got, err)
	}
}

func TestLinkedTokenizedHoldKeepsMissionAndTokenFence(t *testing.T) {
	s := New(t.TempDir())
	const ref = "Alpha@m-1234abcd"
	hold, token, err := s.HoldTokenized("Alpha", "linked hold", HoldOptions{MissionRef: ref})
	if err != nil || hold.MissionRef != ref || token == "" {
		t.Fatalf("linked hold = %+v, %v", hold, err)
	}
	path, err := s.path("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(raw, &doc); err != nil || doc.SchemaVersion != 4 || doc.HoldTokenSHA256 == "" || doc.MissionRef != ref {
		t.Fatalf("linked hold did not retain the token and Mission writer fences: %v", err)
	}
	if _, err := s.Release("Alpha", "legacy release"); err == nil {
		t.Fatal("legacy release cleared a tokenized hold")
	}
	released, err := s.ReleaseTokenized("Alpha", "linked release", token)
	if err != nil || released.State != Released || released.MissionRef != ref {
		t.Fatalf("linked release = %+v, %v", released, err)
	}
	legacy, err := s.Hold("Alpha", "new unlinked hold")
	if err != nil || legacy.MissionRef != "" {
		t.Fatalf("unlinked replacement inherited the prior Mission: %+v, %v", legacy, err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc = document{}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.SchemaVersion != 2 || doc.MissionRef != "" {
		t.Fatalf("unlinked replacement did not use legacy v2: %v", err)
	}
}

func TestHoldRefusesNoncanonicalMissionWithoutWriting(t *testing.T) {
	s := New(t.TempDir())
	for _, ref := range []string{"Alpha#1", "m-1234abcd", "Beta@m-1234abcd", "Alpha@m-ffffffff "} {
		if _, err := s.HoldWithOptions("Alpha", "fixture", HoldOptions{MissionRef: ref}); err == nil {
			t.Fatalf("hold accepted %q", ref)
		}
	}
	if got, err := s.Read("Alpha"); err != nil || got != (Lease{}) {
		t.Fatalf("invalid holds wrote state: %+v, %v", got, err)
	}
}
