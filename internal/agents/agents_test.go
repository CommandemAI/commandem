package agents

import (
	"path/filepath"
	"testing"
	"time"
)

func TestValidModes(t *testing.T) {
	for _, m := range []string{"plan", "acceptEdits", "dontAsk", "bypassPermissions", "default"} {
		if !ValidModes[m] {
			t.Errorf("%q should be a valid mode", m)
		}
	}
	for _, m := range []string{"", "yolo", "auto", "write"} {
		if ValidModes[m] {
			t.Errorf("%q should NOT be a valid mode", m)
		}
	}
}

func TestStoreRoundTripAndPhases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")

	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (missing file): %v", err)
	}
	if s.Get("Nope") != nil {
		t.Error("expected nil for unknown project")
	}

	st := &State{
		Project:   "Demo",
		Task:      "add a usage section to the README",
		Plan:      "1. read README\n2. append section",
		Phase:     Planned,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.Set(st); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if st.UpdatedAt.IsZero() {
		t.Error("Set should stamp UpdatedAt")
	}

	// Reload from disk: confirms atomic save + parse-back.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (reload): %v", err)
	}
	got := s2.Get("Demo")
	if got == nil {
		t.Fatal("Demo missing after reload")
	}
	if got.Phase != Planned || got.Task != st.Task || got.Plan != st.Plan {
		t.Errorf("round-trip mismatch: %+v", got)
	}

	// Phase transition planned -> executed persists.
	got.Phase = Executed
	if err := s2.Set(got); err != nil {
		t.Fatalf("Set (transition): %v", err)
	}
	s3, _ := LoadStoreAt(path)
	if s3.Get("Demo").Phase != Executed {
		t.Errorf("phase transition not persisted: %v", s3.Get("Demo").Phase)
	}
}

func TestStoreConcurrentSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() {
			_ = s.Set(&State{Project: "P", Task: "t", Phase: Planned, CreatedAt: time.Now()})
			done <- struct{}{}
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	if reloaded, err := LoadStoreAt(path); err != nil || reloaded.Get("P") == nil {
		t.Fatalf("store corrupted after concurrent saves: err=%v", err)
	}
}
