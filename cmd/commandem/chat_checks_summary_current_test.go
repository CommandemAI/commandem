package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/chatchecks"
)

func TestChatCheckSummaryRevalidatesCurrentCandidate(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "summary-session", true); err != nil {
		t.Fatal(err)
	}
	outcome := filepath.Join(v.Workspace, "outcome")
	if err := os.WriteFile(outcome, []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	attempt, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || attempt.Status != "verified" {
		t.Fatalf("healthy real gate: %+v %v", attempt, err)
	}
	assertSummary := func(verified, unverified int) {
		t.Helper()
		got, err := history.Summary(v.Project, v.Root)
		if err != nil || got.Status != "available" || got.Linked != 1 || got.Verified != verified || got.Unverified != unverified {
			t.Fatalf("summary: %+v %v", got, err)
		}
	}
	assertSummary(1, 0)
	if err := os.WriteFile(outcome, []byte("later work"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := history.Debrief(context.Background(), v.ID)
	if err != nil || d.Status != "unverified" {
		t.Fatalf("delivered drift opposite: %+v %v", d, err)
	}
	assertSummary(0, 1)
	if err := os.WriteFile(outcome, []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	assertSummary(1, 0)
	moved := v.Workspace + "-temporarily-unavailable"
	if err := os.Rename(v.Workspace, moved); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Rename(moved, v.Workspace); err != nil {
			t.Error(err)
		}
	})
	assertSummary(0, 1)
}
