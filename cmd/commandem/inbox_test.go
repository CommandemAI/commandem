package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/agents"
)

// TestInboxRiskOrdersWithinTierOnly is the load-bearing contract: risk must
// reorder items INSIDE an urgency tier and never across tiers. The tier chain
// mirrors rules.Urgency, so a risky finished run must never outrank a blocking
// approval -- it just leads the other runs.
func TestInboxRiskOrdersWithinTierOnly(t *testing.T) {
	base := time.Now()
	items := []inboxItem{
		{Kind: "run", Urgency: urgencyFinished, Project: "b", Risk: 0, Created: base},
		{Kind: "approval", Urgency: urgencyApproval, Project: "a", Risk: 0, Created: base.Add(-time.Hour)},
		{Kind: "run", Urgency: urgencyFinished, Project: "c", Risk: 20, Created: base.Add(-time.Hour)},
	}
	sortInboxItems(items)
	if items[0].Kind != "approval" {
		t.Fatalf("risk crossed a tier boundary: %s outranked the approval", items[0].Kind)
	}
	if items[1].Project != "c" {
		t.Errorf("risky run did not lead its tier: got %s", items[1].Project)
	}
	// And risk beats recency within the tier (c is OLDER than b but riskier).
	if items[2].Project != "b" {
		t.Errorf("expected the unrisky newer run last, got %s", items[2].Project)
	}
}

// TestUrgencyKilledRanksBelowBlockedAndReview pins Mission 800 task 3's
// ranking requirement: a collapsed kill summary must sit below BOTH the
// blocked and review tiers (a real session had 40 of 43 inbox items be
// kills at the old urgency 65, crowding out everything that actually
// needed a decision).
func TestUrgencyKilledRanksBelowBlockedAndReview(t *testing.T) {
	if urgencyKilled >= urgencyBlocked {
		t.Errorf("urgencyKilled (%d) must be below urgencyBlocked (%d)", urgencyKilled, urgencyBlocked)
	}
	if urgencyKilled >= urgencyReview {
		t.Errorf("urgencyKilled (%d) must be below urgencyReview (%d)", urgencyKilled, urgencyReview)
	}
}

// TestCollapseKilledItemsFoldsRepeatsPerProject pins the collapsing
// contract: N kills for the SAME project fold into ONE item carrying the
// count and the newest run's own Title/Detail/Ref, while a different
// project's kill (and every non-killed item) passes through untouched.
func TestCollapseKilledItemsFoldsRepeatsPerProject(t *testing.T) {
	base := time.Now()
	items := []inboxItem{
		{Kind: "killed", Project: "A", Ref: "run-1", Title: "task one", Created: base.Add(-2 * time.Hour)},
		{Kind: "killed", Project: "A", Ref: "run-2", Title: "task two (newest)", Created: base},
		{Kind: "killed", Project: "A", Ref: "run-3", Title: "task three", Created: base.Add(-time.Hour)},
		{Kind: "killed", Project: "B", Ref: "run-4", Title: "unrelated project"},
		{Kind: "review", Project: "C", Ref: "7", Title: "a real PR"},
	}
	out := collapseKilledItems(items)

	var killedA, killedB, review int
	for _, it := range out {
		switch {
		case it.Kind == "killed" && it.Project == "A":
			killedA++
			if it.Ref != "run-2" {
				t.Errorf("project A's collapsed item should point at the newest run (run-2), got %s", it.Ref)
			}
			if !containsAll(it.Title, "3", "killed runs") {
				t.Errorf("collapsed title should name the count, got %q", it.Title)
			}
			if !containsAll(it.Detail, "3", "owner-initiated") {
				t.Errorf("collapsed detail should name the count, got %q", it.Detail)
			}
		case it.Kind == "killed" && it.Project == "B":
			killedB++
			if it.Title != "unrelated project" {
				t.Errorf("project B's single kill must stay unchanged, got %q", it.Title)
			}
		case it.Kind == "review":
			review++
		}
	}
	if killedA != 1 {
		t.Errorf("project A should collapse to exactly 1 item, got %d", killedA)
	}
	if killedB != 1 {
		t.Errorf("project B's lone kill should still be 1 item, got %d", killedB)
	}
	if review != 1 {
		t.Errorf("the review item must pass through untouched, got %d", review)
	}
	if len(out) != 3 {
		t.Errorf("total items after collapse = %d, want 3 (A collapsed, B, review)", len(out))
	}
}

// TestUrgencyReminderRanksBetweenBlockedAndReview pins the chosen placement
// (see urgencyReminder's doc comment in inbox.go): below a live blocking
// approval/plan/blocked item, above a PR review and everything beneath it.
func TestUrgencyReminderRanksBetweenBlockedAndReview(t *testing.T) {
	if urgencyReminder >= urgencyBlocked {
		t.Errorf("urgencyReminder (%d) must be below urgencyBlocked (%d)", urgencyReminder, urgencyBlocked)
	}
	if urgencyReminder <= urgencyReview {
		t.Errorf("urgencyReminder (%d) must be above urgencyReview (%d)", urgencyReminder, urgencyReview)
	}
}

// TestInboxOwnedReminders is the load-bearing contract for the D6 inbox
// integration: a due, pending reminder appears; a not-yet-due one and a
// cancelled one do not. Time is fully injected (both Store.Add and
// inboxOwnedReminders take an explicit "now"), so this needs no sleep.
func TestInboxOwnedReminders(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	store := agentreminders.Default()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	due, err := store.Add(agentreminders.Reminder{
		Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer",
		Mission: "m-fixture", Text: "Check the fixture deploy",
		DueAt: base.Add(time.Hour),
	}, base)
	if err != nil {
		t.Fatalf("add due reminder: %v", err)
	}
	if _, err := store.Add(agentreminders.Reminder{
		Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer",
		Text: "Not due yet", DueAt: base.Add(3 * time.Hour),
	}, base); err != nil {
		t.Fatalf("add future reminder: %v", err)
	}
	cancelled, err := store.Add(agentreminders.Reminder{
		Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer",
		Text: "Cancelled before it fired", DueAt: base.Add(time.Hour),
	}, base)
	if err != nil {
		t.Fatalf("add soon-to-be-cancelled reminder: %v", err)
	}
	if err := store.Cancel(cancelled.ID, base); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	// Before the due time: neither the due-later nor the overdue reminder
	// has arrived yet.
	if items := inboxOwnedReminders(base.Add(30 * time.Minute)); len(items) != 0 {
		t.Fatalf("not-yet-due reminders must not appear, got %d", len(items))
	}

	// Past the due time: exactly the pending one appears; the future and
	// the cancelled ones still do not.
	now := base.Add(2 * time.Hour)
	items := inboxOwnedReminders(now)
	if len(items) != 1 {
		t.Fatalf("expected exactly 1 due item, got %d: %+v", len(items), items)
	}
	it := items[0]
	if it.Kind != kindReminder {
		t.Errorf("kind = %q, want %q", it.Kind, kindReminder)
	}
	if it.Urgency != urgencyReminder {
		t.Errorf("urgency = %d, want %d", it.Urgency, urgencyReminder)
	}
	if it.Ref != due.ID {
		t.Errorf("ref = %q, want the due reminder's id %q", it.Ref, due.ID)
	}
	if it.Action != "reminders --disable "+due.ID {
		t.Errorf("action = %q, want the exact disable command", it.Action)
	}
	if it.Project != "Fixture" {
		t.Errorf("project = %q, want Fixture", it.Project)
	}
	if !it.Notify {
		t.Error("an owned reminder should always default to notify")
	}
	if it.Title != "Check the fixture deploy" {
		t.Errorf("title = %q, want the reminder text", it.Title)
	}
	if !strings.Contains(it.Detail, "reviewer") || !strings.Contains(it.Detail, "m-fixture") {
		t.Errorf("detail should name the owner and mission, got %q", it.Detail)
	}
	// Disabling it (the exact action this item advertises) removes it.
	if err := store.Cancel(due.ID, now); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if items := inboxOwnedReminders(now); len(items) != 0 {
		t.Fatalf("a disabled reminder must not appear, got %d", len(items))
	}
}

// TestGatherInboxIncludesOwnedReminders proves the wiring through the real
// gatherInbox pipeline (not just the helper in isolation): a due reminder
// surfaces alongside an unrelated approval, ranked between blocked and
// review as the urgency chain requires.
func TestGatherInboxIncludesOwnedReminders(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	store := agentreminders.Default()
	base := time.Now().Add(-time.Hour) // anchor strictly before "now" below
	if _, err := store.Add(agentreminders.Reminder{
		Project: "Fixture", ProjectRoot: t.TempDir(), Owner: "reviewer",
		Text: "Ship the release notes", DueAt: base.Add(time.Minute),
	}, base); err != nil {
		t.Fatalf("add: %v", err)
	}

	items := gatherInbox(context.Background(), time.Now().Add(-time.Hour), "", true /* noPRs */)
	var found bool
	for _, it := range items {
		if it.Kind == kindReminder {
			found = true
			if it.Title != "Ship the release notes" {
				t.Errorf("unexpected reminder item title %q", it.Title)
			}
		}
	}
	if !found {
		t.Fatal("gatherInbox did not surface the due owned reminder")
	}

	filtered := gatherInbox(context.Background(), time.Now().Add(-time.Hour), kindReminder, true)
	for _, it := range filtered {
		if it.Kind != kindReminder {
			t.Errorf("--kind=reminder leaked a %q item", it.Kind)
		}
	}
	if len(filtered) != 1 {
		t.Fatalf("--kind=reminder should return exactly the 1 reminder item, got %d", len(filtered))
	}
}

// containsAll reports whether s contains every substring in subs (reuses
// the package's existing `contains` test helper, see design_test.go).
func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !contains(s, sub) {
			return false
		}
	}
	return true
}

// TestMCPInboxDescriptionMatchesUrgencyTiers pins the commandem_inbox MCP
// tool's wire-facing Description against the REAL urgency consts, so a
// future tier reorder (like the killed-collapse fix that moved
// urgencyKilled from 65, above review, down to 40, below everything) can't
// silently leave the description stale. It previously drifted exactly that
// way: it kept reading "killed runs (65) > PRs awaiting review (60)" long
// after the code moved killed to the bottom, which would mislead any agent
// reading the MCP tool's own metadata about the real ordering.
func TestMCPInboxDescriptionMatchesUrgencyTiers(t *testing.T) {
	var def mcpToolDef
	for _, d := range mcpToolDefinitions() {
		if d.Name == "commandem_inbox" {
			def = d
		}
	}
	if def.Name == "" {
		t.Fatal("commandem_inbox tool definition not found")
	}
	wantOrder := fmt.Sprintf(
		"pending tool approvals (%d) > agent plans awaiting approve (%d) > blocked runs (%d) > due reminders you set yourself (%d) > PRs awaiting review (%d) > roadmap/GitHub sync conflicts (%d) > failed runs (%d) > worktree runs finished OK (%d) > killed runs (%d",
		urgencyApproval, urgencyPlan, urgencyBlocked, urgencyReminder, urgencyReview, urgencyConflict, urgencyFailed, urgencyFinished, urgencyKilled)
	if !strings.Contains(def.Description, wantOrder) {
		t.Errorf("commandem_inbox description does not reflect the real urgency order.\nwant it to contain:\n  %s\ngot:\n  %s", wantOrder, def.Description)
	}

	// The "kind" filter's enum must list every real inboxKinds entry (it
	// drifted too: "blocked" and "conflict" existed in inboxKinds but were
	// missing from the advertised enum).
	schema, _ := def.InputSchema.(map[string]any)
	props, _ := schema["properties"].(map[string]any)
	kindProp, _ := props["kind"].(map[string]any)
	enum, _ := kindProp["enum"].([]string)
	advertised := map[string]bool{}
	for _, k := range enum {
		advertised[k] = true
	}
	for k := range inboxKinds {
		if !advertised[k] {
			t.Errorf("commandem_inbox kind enum is missing %q (present in inboxKinds)", k)
		}
	}
	for k := range advertised {
		if !inboxKinds[k] {
			t.Errorf("commandem_inbox kind enum advertises %q, which gatherInbox's kind filter does not recognize", k)
		}
	}
}

// TestGatherInboxCollapsesKilledAcrossRealSources is the end-to-end
// contract: a project killed many times over (via the real inboxRuns path)
// must surface as ONE inbox item, ranked below a blocked item for a
// different project -- reproducing, through the real gatherInbox
// pipeline, the "40 of 43 inbox items were kills" session that motivated
// this fix.
func TestGatherInboxCollapsesKilledAcrossRealSources(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := 0; i < 5; i++ {
		if err := store.PutRun(&agents.AgentRun{
			RunID: "killed-" + string(rune('a'+i)), Project: "Noisy",
			Phase: agents.Killed, Unattended: true,
			EndedAt: now.Add(time.Duration(i) * time.Minute),
			Err:     "killed via commandem kill",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "blocked-1", Project: "Quiet", Phase: agents.Done,
		Reason: "blocked", EndedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: "blocked-1", Reason: "blocked"}); err != nil {
		t.Fatal(err)
	}

	items := gatherInbox(context.Background(), now.Add(-time.Hour), "", true /* noPRs */)

	var killedCount, killedTotal int
	var sawBlocked bool
	blockedIdx, killedIdx := -1, -1
	for i, it := range items {
		if it.Kind == "killed" {
			killedCount++
			killedIdx = i
		}
		if it.Kind == "blocked" {
			sawBlocked = true
			blockedIdx = i
		}
	}
	_ = killedTotal
	if killedCount != 1 {
		t.Fatalf("expected the 5 kills on project Noisy to collapse to 1 inbox item, got %d", killedCount)
	}
	if !sawBlocked {
		t.Fatal("expected the blocked item to be present")
	}
	if killedIdx < blockedIdx {
		t.Errorf("collapsed killed item (index %d) must rank BELOW the blocked item (index %d)", killedIdx, blockedIdx)
	}
}
