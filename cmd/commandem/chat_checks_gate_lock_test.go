package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestChatCheckGateDoesNotBlockSuccessfulTurnBinding(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "same-session", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	healthy, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || healthy.Status != "verified" {
		t.Fatalf("healthy gate: %+v %v", healthy, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	entered, resume := make(chan struct{}), make(chan struct{})
	var once sync.Once
	runner := func(ctx context.Context, root string, c gatecontract.GateCheck, fixture, control string) gatecontract.CommandExecution {
		result := gatecontract.RunControl(ctx, root, c, fixture, control)
		once.Do(func() {
			close(entered)
			select {
			case <-resume:
			case <-ctx.Done():
			}
		})
		return result
	}
	type checked struct {
		attempt chatchecks.Attempt
		err     error
	}
	done := make(chan checked, 1)
	go func() { a, err := history.Check(ctx, v.ID, runner); done <- checked{a, err} }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("instrument: real gate runner never entered")
	}
	bound := make(chan error, 1)
	go func() { bound <- history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "same-session", true) }()
	received := false
	select {
	case err := <-bound:
		received = true
		if err != nil {
			t.Errorf("same-session binding failed while gate held: %v", err)
		}
	case <-time.After(time.Second):
		t.Error("successful turn binding blocked behind gate execution")
	}
	close(resume)
	select {
	case result := <-done:
		if result.err != nil || result.attempt.Status != "verified" || result.attempt.Sequence != 2 {
			t.Errorf("gate result: %+v %v", result.attempt, result.err)
		}
	case <-ctx.Done():
		t.Fatal("instrument: checker did not close after release")
	}
	if !received {
		select {
		case err := <-bound:
			if err != nil {
				t.Error(err)
			}
		case <-ctx.Done():
			t.Fatal("instrument: binding did not close")
		}
	}
	latest, err := history.Load(v.ID)
	if err != nil || latest.CheckSequence != 2 || latest.SessionID != "same-session" {
		t.Fatalf("concurrent state lost: %+v %v", latest, err)
	}
}
