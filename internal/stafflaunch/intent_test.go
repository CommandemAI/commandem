package stafflaunch

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

func launchFixture(t *testing.T) (Store, Intent, time.Time) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("private launch-intent file modes require Unix permissions")
	}
	now := time.Unix(200, 0).UTC()
	s := New(filepath.Join(t.TempDir(), "launch-intents"))
	intent, err := s.Create(Spec{
		BoardID: "sq-1234abcd", Role: squadron.StaffAuditor, Project: "Fixture",
		ExpectedPriorLaneKey: "Fixture\x01tab:old", ExpectedLaneKey: "Fixture\x01tab:new",
		AuthorizingLaneKey: "Commandem\x01admiral",
	}, now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	return s, intent, now
}

func TestStaffLaunchIntentSnapshotAndOneUse(t *testing.T) {
	s, intent, now := launchFixture(t)
	if !intentID.MatchString(intent.ID) {
		t.Fatal("intent ID is not 32 lowercase hex digits")
	}
	snapshot, err := s.Read(intent.ID, now)
	if err != nil || snapshot != intent {
		t.Fatalf("non-consuming snapshot changed intent: %v", err)
	}
	info, err := os.Stat(filepath.Join(s.dir, intent.ID+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("intent is not private: %v", err)
	}
	wrong := snapshot
	wrong.AuthorizingLaneKey = "Commandem\x01tab:other"
	if err := s.Consume(wrong, now); err == nil {
		t.Fatal("changed authority snapshot was consumed")
	}
	if err := s.Consume(snapshot, now); err != nil {
		t.Fatalf("exact snapshot was refused: %v", err)
	}
	if err := New(s.dir).Consume(snapshot, now); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("replay of consumed intent: got %v, want unavailable", err)
	}
}

func TestStaffLaunchIntentExpiresAtBoundary(t *testing.T) {
	s, intent, _ := launchFixture(t)
	if _, err := s.Read(intent.ID, intent.ExpiresAt); !errors.Is(err, ErrExpired) {
		t.Fatalf("read at expiry: %v", err)
	}
	if err := s.Consume(intent, intent.ExpiresAt); !errors.Is(err, ErrExpired) {
		t.Fatalf("consume at expiry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, intent.ID+".json")); err != nil {
		t.Fatalf("expired validation removed the intent: %v", err)
	}
}

func TestStaffLaunchIntentHasOneConcurrentConsumer(t *testing.T) {
	s, intent, now := launchFixture(t)
	results := make(chan error, 2)
	for range cap(results) {
		go func() { results <- New(s.dir).Consume(intent, now) }()
	}
	consumed := 0
	for range cap(results) {
		err := <-results
		if err == nil {
			consumed++
		} else if !errors.Is(err, ErrUnavailable) && !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	if consumed != 1 {
		t.Fatalf("consumed %d times, want one", consumed)
	}
}
