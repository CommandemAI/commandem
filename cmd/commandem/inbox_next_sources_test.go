package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/nextitem"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

func fakeSources(inbox []inboxItem, errs map[string]error, snap *snapshot.Snapshot, snapErr error, st *State) nextSources {
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	return nextSources{
		inbox:    func(context.Context, time.Time, bool) ([]inboxItem, map[string]error) { return inbox, errs },
		snapshot: func(context.Context) (*snapshot.Snapshot, error) { return snap, snapErr },
		state:    func() *State { return st },
		agents:   func(*snapshot.Snapshot, *State, time.Time) []StalledSession { return nil },
	}
}

func emptySnap() *snapshot.Snapshot { return &snapshot.Snapshot{} }

// An empty list from a failed source must never read as "Nothing is waiting
// on you". Each source failing is reported by name, the line says so, and the
// exit code stays 0.
func TestEachFailedSourceIsReportedNotSilentlyEmpty(t *testing.T) {
	boom := errors.New("disk on fire")
	cases := []struct {
		name string
		src  nextSources
		want []string // sources in error
	}{
		{"approvals", fakeSources(nil, map[string]error{"approvals": boom}, emptySnap(), nil, nil), []string{"approvals"}},
		{"runs", fakeSources(nil, map[string]error{"runs": boom}, emptySnap(), nil, nil), []string{"runs"}},
		{"snapshot", fakeSources(nil, nil, nil, boom, nil), []string{"snapshot", "stalled"}},
	}
	for _, c := range cases {
		res := gatherWaiting(context.Background(), c.src, time.Now(), true)
		got := nextitem.Failed(res.Sources)
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: failed = %v, want %v", c.name, got, c.want)
		}
		p := nextPayload(res, "")
		line := p["line"].(string)
		if strings.Contains(line, "Nothing is waiting") || !strings.Contains(line, "couldn't check: "+strings.Join(c.want, ", ")) {
			t.Errorf("%s: line = %q", c.name, line)
		}
		if emitNext(res, true, "") != 0 {
			t.Errorf("%s: exit code must stay 0", c.name)
		}
		if res.Sources[c.want[0]].Error == "" {
			t.Errorf("%s: error text missing", c.name)
		}
	}
	// Healthy and empty still says so.
	res := gatherWaiting(context.Background(), fakeSources(nil, nil, emptySnap(), nil, nil), time.Now(), true)
	if l := nextPayload(res, "")["line"]; l != "Nothing is waiting on you." {
		t.Errorf("healthy empty line = %q", l)
	}
	for _, name := range []string{"approvals", "runs", "snapshot", "stalled"} {
		if res.Sources[name].Status != nextitem.SourceOK {
			t.Errorf("%s not ok on a healthy gather", name)
		}
	}
}

func TestApprovalReasonHoldsToolNameNotCommand(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2c3", 6)
	long := strings.Repeat("x", 600)
	raw := []inboxItem{{
		Kind: "approval", Urgency: 100, Project: "alpha", Ref: "ap1",
		Title: "Bash: curl -H 'Authorization: " + token + "' " + long,
	}, {
		Kind: "plan", Urgency: 70, Project: "alpha", Ref: "r1", Title: "use " + token + " to deploy",
	}}
	res := gatherWaiting(context.Background(), fakeSources(raw, nil, emptySnap(), nil, nil), time.Now(), true)
	for _, it := range res.Items {
		if strings.Contains(it.Reason, "curl") || strings.Contains(it.Reason, token) || strings.Contains(it.Detail, token) {
			t.Fatalf("leak in %+v", it)
		}
		if len([]rune(it.Detail)) > 205 {
			t.Fatalf("detail unbounded: %d", len(it.Detail))
		}
	}
	if !strings.HasPrefix(res.Items[0].Reason, "waiting on your approval: Bash") || res.Items[0].Detail == "" {
		t.Fatalf("approval row = %+v", res.Items[0])
	}
}

func TestMutedCountAndApprovalsIgnoreMute(t *testing.T) {
	now := time.Now()
	ok := false
	snap := &snapshot.Snapshot{Projects: []project.Project{
		{Name: "quiet", IsPeriodic: true, CheckOK: &ok},
		{Name: "loud", IsPeriodic: true, CheckOK: &ok},
	}}
	st := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{"quiet": {Until: now.Add(time.Hour)}}}
	raw := []inboxItem{{Kind: "approval", Urgency: 100, Project: "quiet", Ref: "ap", Title: "Bash"}}
	res := gatherWaiting(context.Background(), fakeSources(raw, nil, snap, nil, st), now, true)
	if res.MutedCount != 1 {
		t.Errorf("muted_count = %d, want 1 (the snoozed project's failing check)", res.MutedCount)
	}
	ids := []string{}
	for _, it := range res.Items {
		ids = append(ids, it.ID)
	}
	if len(ids) != 2 || ids[0] != "approval:quiet:ap" || ids[1] != "check:loud" {
		t.Errorf("rows = %v: the snoozed project's approval stays, its check is hidden", ids)
	}
}

func TestAfterFoundReportsAVanishedCursor(t *testing.T) {
	raw := []inboxItem{{Kind: "approval", Urgency: 100, Project: "a", Ref: "1", Title: "Bash"}}
	res := gatherWaiting(context.Background(), fakeSources(raw, nil, emptySnap(), nil, nil), time.Now(), true)
	if _, present := nextPayload(res, "")["after_found"]; present {
		t.Error("after_found must be absent without --after")
	}
	if nextPayload(res, "approval:a:1")["after_found"] != true || nextPayload(res, "gone:x:y")["after_found"] != false {
		t.Error("after_found wrong")
	}
}

// A finished run on a project the snapshot does not list (a hidden workbench
// lane) cannot be opened as a project, so the walk skips it; an approval for
// the same lane is a decision and stays. With the snapshot unreadable nothing
// is skipped on a guess.
func TestHiddenLaneRunRowsAreSkippedButDecisionsStay(t *testing.T) {
	raw := []inboxItem{
		{Kind: "run", Urgency: 45, Project: "Lane-1", Ref: "r1", Title: "t"},
		{Kind: "run", Urgency: 45, Project: "Visible", Ref: "r2", Title: "t"},
		{Kind: "approval", Urgency: 100, Project: "Lane-1", Ref: "ap", Title: "Bash"},
	}
	snap := &snapshot.Snapshot{Projects: []project.Project{{Name: "Visible"}}}
	res := gatherWaiting(context.Background(), fakeSources(raw, nil, snap, nil, nil), time.Now(), true)
	got := []string{}
	for _, it := range res.Items {
		got = append(got, it.ID)
	}
	if len(got) != 2 || got[0] != "approval:Lane-1:ap" || got[1] != "run:Visible:r2" {
		t.Errorf("rows = %v", got)
	}
	res = gatherWaiting(context.Background(), fakeSources(raw, nil, nil, errors.New("down"), nil), time.Now(), true)
	if len(res.Items) != 3 {
		t.Errorf("an unreadable snapshot must not hide rows, got %d", len(res.Items))
	}
}

// The asked:<project> row is per project, so it carries the redacted tail of
// the asking message; the app marks only a chat whose transcript contains it.
func TestAskedRowCarriesAskExcerptRedacted(t *testing.T) {
	now := time.Now()
	tail := "Use sk-ant-api03-" + strings.Repeat("a1B2c3D4", 6) + " ok?\nWhich approach do you want me to take?"
	snap := &snapshot.Snapshot{Projects: []project.Project{{
		Name: "p",
		Claude: &project.ClaudeStatus{WaitingInput: true, WaitingSince: now.Add(-2 * time.Hour),
			LastRole: "assistant", LastAssistantTail: tail},
	}}}
	res := gatherWaiting(context.Background(), fakeSources(nil, nil, snap, nil, nil), now, true)
	var got *nextitem.Item
	for i := range res.Items {
		if res.Items[i].ID == "asked:p" {
			got = &res.Items[i]
		}
	}
	if got == nil {
		t.Fatalf("no asked:p row in %+v", res.Items)
	}
	if got.Anchor != "last-ask" || !strings.Contains(got.AskExcerpt, "Which approach do you want me to take?") {
		t.Fatalf("anchor %q excerpt %q", got.Anchor, got.AskExcerpt)
	}
	if strings.Contains(got.AskExcerpt, "sk-ant-api03") {
		t.Fatalf("secret in excerpt: %q", got.AskExcerpt)
	}
}
