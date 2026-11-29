package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/store"
)

func TestExactLaneAnnounceDoesNotWaitForCoordinatorLock(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	sq := squadron.New("Coordinator fixture", namedBaselineProject, time.Now())
	sq.Coordinator = "coordinator"
	if _, err := sq.Join(squadron.JoinInput{ID: "coordinator"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	st := squadron.Open()
	if err := st.Create(sq); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SQUADRON", sq.ID)
	t.Setenv("COMMANDEM_SQUADRON_MEMBER", "coordinator")
	release, err := store.Lock(filepath.Join(st.Dir(), sq.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan chatLanesCommandResult, 1)
	go func() {
		done <- chatLanesRun(t, false, "announce", "--to", namedBaselineAddressA, "--from", "claude", "--yes", "--json", namedBaselineProject, "fixture note")
	}()
	select {
	case result := <-done:
		release()
		if !strings.Contains(result.stderr, "heartbeat skipped") {
			t.Fatalf("contention must be disclosed: %s", result.stderr)
		}
		if result.code != 0 {
			t.Fatalf("announce failed: %s", result.stderr)
		}
	case <-time.After(2 * time.Second):
		release()
		<-done
		t.Fatal("announce blocked before durable staging on a best-effort coordinator heartbeat")
	}
	history := chatLanesRun(t, false, "announce", "--history", "--json")
	if history.code != 0 || !strings.Contains(history.stdout, `"staged_exact"`) || !strings.Contains(history.stdout, `"lifecycle": "staged"`) {
		t.Fatalf("history must disclose staging, not provider delivery: %s %s", history.stdout, history.stderr)
	}
	notes, err := announce.List()
	if err != nil || len(notes) != 1 || notes[0].To != namedBaselineAddressA {
		t.Fatalf("durable exact-lane note absent: %+v %v", notes, err)
	}
}
