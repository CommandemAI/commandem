package main

import (
	"context"
	"errors"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/nextitem"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/workspace"
	"strings"
	"testing"
	"time"
)

func TestUnreadableWorkspaceMembershipIsNotKnownOtherWorkspace(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	roleFixture(t, "")
	activateWorkspace(t, workspace.Workspace{Name: "focus", Projects: []string{"explicit"}, Smartgroup: "dirty"})
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{RunID: "membership", Project: "role-fixture", Task: "synthetic", Plan: "synthetic", Phase: agents.AwaitingApproval}); err != nil {
		t.Fatal(err)
	}
	old := inboxSnapshotFetch
	defer func() { inboxSnapshotFetch = old }()
	inboxSnapshotFetch = func(context.Context) (*snapshot.Snapshot, error) {
		return nil, errors.New("synthetic membership read failure")
	}
	ctx, hidden := withInboxHiddenCounter(context.Background())
	rows, errs := gatherInboxStatus(ctx, time.Time{}, "", true)
	if len(rows) != 0 {
		t.Fatalf("unknown membership leaked rows: %+v", rows)
	}
	if *hidden != 0 || errs["workspace"] == nil {
		t.Errorf("unknown scope reported as known elsewhere: hidden=%d errs=%v", *hidden, errs)
	}
	code, out, _ := roleVerb(t, "inbox", "--no-prs", "--json")
	if code == 0 || !strings.Contains(out, `"workspace"`) || !strings.Contains(out, `"out_of_workspace": 0`) {
		t.Errorf("CLI hides scope failure: %d %s", code, out)
	}
	src := nextSources{inbox: func(c context.Context, _ time.Time, _ bool) ([]inboxItem, map[string]error) {
		return gatherInboxStatus(c, time.Time{}, "", true)
	}, snapshot: func(context.Context) (*snapshot.Snapshot, error) { return &snapshot.Snapshot{}, nil }, state: func() *State { return &State{} }, agents: func(*snapshot.Snapshot, *State, time.Time) []StalledSession { return nil }}
	res := gatherWaiting(context.Background(), src, time.Time{}, true)
	if res.OutOfWorkspace != 0 || res.Sources["workspace"].Status != nextitem.SourceError {
		t.Errorf("next join lost unknown scope: %+v", res)
	}
	// A healthy resolution can establish actual exclusion, preserving disclosure.
	inboxSnapshotFetch = func(context.Context) (*snapshot.Snapshot, error) { return &snapshot.Snapshot{}, nil }
	ctx, hidden = withInboxHiddenCounter(context.Background())
	rows, errs = gatherInboxStatus(ctx, time.Time{}, "", true)
	if len(rows) != 0 || *hidden != 1 || errs["workspace"] != nil {
		t.Errorf("known exclusion broken: rows=%+v hidden=%d errs=%v", rows, *hidden, errs)
	}
}
