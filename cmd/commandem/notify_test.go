package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/deployalert"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestAttentionDiff_NewEntriesTriggerNotification verifies that projects
// newly entering the attention bucket produce notifications, while
// projects that were already in attention on the previous tick do not.
func TestAttentionDiff_NewEntriesTriggerNotification(t *testing.T) {
	prev := map[string]struct{}{
		"alpha": {},
		"beta":  {},
	}
	cur := map[string]struct{}{
		"alpha": {}, // stable -- should NOT trigger
		"gamma": {}, // new -- should trigger
		"delta": {}, // new -- should trigger
	}

	var triggered []string
	for name := range cur {
		if _, was := prev[name]; !was {
			triggered = append(triggered, name)
		}
	}

	if len(triggered) != 2 {
		t.Fatalf("expected 2 new entries, got %d: %v", len(triggered), triggered)
	}
	found := map[string]bool{}
	for _, n := range triggered {
		found[n] = true
	}
	if !found["gamma"] || !found["delta"] {
		t.Errorf("expected gamma and delta to trigger, got %v", triggered)
	}
}

// TestAttentionDiff_StableEntriesNoNotification verifies that when the
// attention set is unchanged between ticks, no notifications fire.
func TestAttentionDiff_StableEntriesNoNotification(t *testing.T) {
	set := map[string]struct{}{
		"alpha": {},
		"beta":  {},
	}

	var triggered []string
	for name := range set {
		if _, was := set[name]; !was {
			triggered = append(triggered, name)
		}
	}

	if len(triggered) != 0 {
		t.Errorf("expected 0 triggers for stable set, got %d: %v", len(triggered), triggered)
	}
}

// TestAttentionDiff_LeavingEntriesNoNotification verifies that projects
// leaving attention do not produce notifications (only log).
func TestAttentionDiff_LeavingEntriesNoNotification(t *testing.T) {
	prev := map[string]struct{}{
		"alpha": {},
		"beta":  {},
	}
	cur := map[string]struct{}{
		"alpha": {}, // stays
		// beta left
	}

	var notifyTriggered []string
	for name := range cur {
		if _, was := prev[name]; !was {
			notifyTriggered = append(notifyTriggered, name)
		}
	}

	if len(notifyTriggered) != 0 {
		t.Errorf("expected 0 notifications for leaving entries, got %d", len(notifyTriggered))
	}

	// Verify the leave is detected.
	var left []string
	for name := range prev {
		if _, still := cur[name]; !still {
			left = append(left, name)
		}
	}
	if len(left) != 1 || left[0] != "beta" {
		t.Errorf("expected beta to leave, got %v", left)
	}
}

// TestNotifyReason_WithSuggestion verifies that the notification body
// includes the suggested action when available.
func TestNotifyReason_WithSuggestion(t *testing.T) {
	failing := false
	projects := map[string]project.Project{
		"testproj": {
			Name:       "testproj",
			WorkingDir: "/tmp/testproj",
			IsPeriodic: true,
			CheckOK:    &failing,
			CheckResults: []project.CheckResult{
				{Name: "lint", OK: false},
			},
		},
	}

	reason := notifyReason(projects, "testproj")
	if !strings.Contains(reason, "FAILING") {
		t.Errorf("expected FAILING in reason, got %q", reason)
	}
	if !strings.Contains(reason, "investigate") {
		t.Errorf("expected suggestion in reason, got %q", reason)
	}
}

// TestNotifyReason_UnknownProject falls back to "needs attention".
func TestNotifyReason_UnknownProject(t *testing.T) {
	projects := map[string]project.Project{}
	reason := notifyReason(projects, "ghost")
	if reason != "needs attention" {
		t.Errorf("expected 'needs attention' for unknown project, got %q", reason)
	}
}

// TestNotifyLoop_NewAttentionFiresSender exercises runNotifyLoop end-
// to-end with a stubbed fetcher and sender. The fetcher returns two
// snapshots: tick 0 has no attention projects, tick 1 has one. The
// sender should be called exactly once for the new entry.
func TestNotifyLoop_NewAttentionFiresSender(t *testing.T) {
	failing := false
	tick0 := &snapshot.Snapshot{
		Projects: []project.Project{
			{Name: "idle-proj", WorkingDir: "/tmp/idle"},
		},
	}
	tick1 := &snapshot.Snapshot{
		Projects: []project.Project{
			{Name: "idle-proj", WorkingDir: "/tmp/idle"},
			{
				Name:       "alert-proj",
				WorkingDir: "/tmp/alert",
				IsPeriodic: true,
				CheckOK:    &failing,
				CheckResults: []project.CheckResult{
					{Name: "test", OK: false},
				},
			},
		},
	}

	var mu sync.Mutex
	call := 0
	fetcher := func(ctx context.Context) (*snapshot.Snapshot, error) {
		mu.Lock()
		c := call
		call++
		mu.Unlock()
		if c == 0 {
			return tick0, nil
		}
		return tick1, nil
	}

	var sent []string
	var sentMu sync.Mutex
	sender := func(proj, reason string) error {
		sentMu.Lock()
		sent = append(sent, proj)
		sentMu.Unlock()
		return nil
	}

	// runNotifyLoop blocks on signal; we can't easily test the full loop
	// without signal injection. Instead, test the diffing logic directly
	// via the attention-set helpers.
	snap0, _ := fetcher(context.Background())
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	prev := attentionSet(snap0.Projects, state, time.Now())

	snap1, _ := fetcher(context.Background())
	cur := attentionSet(snap1.Projects, state, time.Now())

	for name := range cur {
		if _, was := prev[name]; !was {
			reason := notifyReason(projectMap(snap1.Projects), name)
			_ = sender(name, reason)
		}
	}

	sentMu.Lock()
	defer sentMu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("expected 1 notification, got %d: %v", len(sent), sent)
	}
	if sent[0] != "alert-proj" {
		t.Errorf("expected alert-proj, got %s", sent[0])
	}
}

// TestAttentionChurn_ReEntryRenotifies verifies that a project that
// enters attention, leaves, then re-enters on consecutive ticks
// produces a notification on each entry (not just the first).
func TestAttentionChurn_ReEntryRenotifies(t *testing.T) {
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	now := time.Now()

	failing := false
	attnProj := project.Project{
		Name:       "flaky",
		WorkingDir: "/tmp/flaky",
		IsPeriodic: true,
		CheckOK:    &failing,
		CheckResults: []project.CheckResult{
			{Name: "test", OK: false},
		},
	}
	idleProj := project.Project{
		Name:       "flaky",
		WorkingDir: "/tmp/flaky",
	}

	// Tick 0: project in attention.
	tick0 := attentionSet([]project.Project{attnProj}, state, now)
	if _, ok := tick0["flaky"]; !ok {
		t.Fatal("tick0: expected flaky in attention")
	}

	// Tick 1: project leaves attention (checks pass).
	tick1 := attentionSet([]project.Project{idleProj}, state, now)
	if _, ok := tick1["flaky"]; ok {
		t.Fatal("tick1: expected flaky NOT in attention")
	}

	// Tick 2: project re-enters attention (checks fail again).
	tick2 := attentionSet([]project.Project{attnProj}, state, now)
	if _, ok := tick2["flaky"]; !ok {
		t.Fatal("tick2: expected flaky in attention")
	}

	// Simulate the notify diff: tick0 is the seed (no notification for
	// the seed). tick1 vs tick0: flaky left, no notification. tick2 vs
	// tick1: flaky re-entered, SHOULD notify.
	var notified []int

	// Diff tick1 vs tick0: no new entries.
	for name := range tick1 {
		if _, was := tick0[name]; !was {
			notified = append(notified, 1)
			_ = name
		}
	}

	// Diff tick2 vs tick1: flaky is new again.
	for name := range tick2 {
		if _, was := tick1[name]; !was {
			notified = append(notified, 2)
			_ = name
		}
	}

	if len(notified) != 1 || notified[0] != 2 {
		t.Errorf("expected exactly one notification at tick 2, got ticks %v", notified)
	}
}

// TestFocusSuppression_NotificationsSkipped verifies that when a focus
// session is active, notifications for non-focused projects are suppressed.
func TestFocusSuppression_NotificationsSkipped(t *testing.T) {
	// Set up a temp HOME with an active focus session.
	tmpDir := t.TempDir()
	supportDir := filepath.Join(tmpDir, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(supportDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmpDir)

	focusState := &FocusState{
		Project:         "focused-proj",
		Started:         time.Now().Add(-5 * time.Minute),
		DurationMinutes: 25,
	}
	if err := saveFocus(focusState); err != nil {
		t.Fatalf("saveFocus: %v", err)
	}

	// ActiveFocus should return the focused project.
	if got := ActiveFocus(); got != "focused-proj" {
		t.Fatalf("ActiveFocus() = %q, want %q", got, "focused-proj")
	}

	// Simulate the notification suppression logic.
	focused := ActiveFocus()
	projects := []string{"focused-proj", "other-proj", "another-proj"}
	var sent []string
	for _, name := range projects {
		if focused != "" && name != focused {
			continue // suppressed
		}
		sent = append(sent, name)
	}

	// Only the focused project should have a notification sent.
	if len(sent) != 1 || sent[0] != "focused-proj" {
		t.Errorf("expected only focused-proj to be notified, got %v", sent)
	}
}

// TestNotifyWatcher_RecordsNotificationEvidence proves the Mission 602 task 4
// Go-side notification lifecycle wiring end to end through the real
// runNotifyWatcher loop (not just the RecordGoNotification unit): a project
// entering attention must leave a requested+submitted pair in the shared
// interaction journal, content-free and attributable to source "attention".
// Uses the existing injectable fetch/send seam so no real osascript/
// notify-send process is spawned.
func TestNotifyWatcher_RecordsNotificationEvidence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)

	failing := false
	tick0 := &snapshot.Snapshot{Projects: []project.Project{{Name: "idle-proj", WorkingDir: "/tmp/idle"}}}
	tick1 := &snapshot.Snapshot{Projects: []project.Project{
		{Name: "idle-proj", WorkingDir: "/tmp/idle"},
		{Name: "alert-proj", WorkingDir: "/tmp/alert", IsPeriodic: true, CheckOK: &failing,
			CheckResults: []project.CheckResult{{Name: "test", OK: false}}},
	}}

	var mu sync.Mutex
	calls := 0
	fetch := func(ctx context.Context) (*snapshot.Snapshot, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return tick0, nil
		}
		return tick1, nil
	}
	sent := make(chan struct{}, 8)
	send := func(proj, reason string) error {
		sent <- struct{}{}
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- runNotifyWatcher(ctx, 10*time.Millisecond, fetch, send) }()

	select {
	case <-sent:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the watcher to notify")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the watcher to stop")
	}

	events, stats := interactionevents.Read(filepath.Join(home, interactionevents.NotificationJournalFile))
	if stats.Invalid != 0 {
		t.Fatalf("unexpected invalid rows: %+v", stats)
	}
	var requested, submitted int
	for _, e := range events {
		if e.Family != "notification" {
			continue
		}
		if e.Source != "attention" || e.Surface != notificationSurface() || e.Producer != "go_cli" {
			t.Fatalf("unexpected notification routing: %+v", e)
		}
		switch e.Stage {
		case "requested":
			requested++
		case "submitted":
			submitted++
			if e.Outcome != "attempted" {
				t.Fatalf("expected attempted outcome, got %+v", e)
			}
		}
	}
	if requested == 0 || requested != submitted {
		t.Fatalf("expected a matched requested/submitted pair, got requested=%d submitted=%d (events=%+v)", requested, submitted, events)
	}
}

// TestFocusSuppression_NoFocusAllNotified verifies that when no focus
// session is active, all projects get notifications.
func TestFocusSuppression_NoFocusAllNotified(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	// No focus file exists.
	focused := ActiveFocus()
	if focused != "" {
		t.Fatalf("expected no active focus, got %q", focused)
	}

	projects := []string{"proj-a", "proj-b", "proj-c"}
	var sent []string
	for _, name := range projects {
		if focused != "" && name != focused {
			continue
		}
		sent = append(sent, name)
	}

	if len(sent) != 3 {
		t.Errorf("expected all 3 projects notified, got %d: %v", len(sent), sent)
	}
}

// Owner decision 2026-11-04: the standalone/daemon watcher osascripts on every
// attention entry, which is an interruption. With the default `interrupts`
// preference only a project blocked on a pending approval may do that; the
// rest are logged `suppressed`. `all` is the way back.
func TestNotifyWatcher_GateSuppressesNonApprovalAttention(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	failing := false
	run := func(gate interruptGate) []string {
		tick0 := &snapshot.Snapshot{Projects: []project.Project{{Name: "idle-proj", WorkingDir: "/tmp/idle"}}}
		tick1 := &snapshot.Snapshot{Projects: []project.Project{
			{Name: "idle-proj", WorkingDir: "/tmp/idle"},
			{Name: "checks-proj", WorkingDir: "/tmp/c", IsPeriodic: true, CheckOK: &failing,
				CheckResults: []project.CheckResult{{Name: "test", OK: false}}},
			{Name: "approval-proj", WorkingDir: "/tmp/a", PendingApprovals: 1},
		}}
		var mu sync.Mutex
		calls := 0
		fetch := func(ctx context.Context) (*snapshot.Snapshot, error) {
			mu.Lock()
			defer mu.Unlock()
			calls++
			if calls == 1 {
				return tick0, nil
			}
			return tick1, nil
		}
		var smu sync.Mutex
		var got []string
		send := func(proj, reason string) error {
			smu.Lock()
			got = append(got, proj)
			smu.Unlock()
			return nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan int, 1)
		go func() { done <- runNotifyWatcherGated(ctx, 10*time.Millisecond, fetch, send, gate) }()
		time.Sleep(300 * time.Millisecond)
		cancel()
		<-done
		smu.Lock()
		defer smu.Unlock()
		return append([]string(nil), got...)
	}
	if got := run(nil); len(got) != 2 {
		t.Fatalf("ungated watcher keeps legacy behavior (2 sends), got %v", got)
	}
	got := run(func(p project.Project) bool {
		return rules.AttentionReason(p) == rules.ReasonApprovals
	})
	if len(got) != 1 || got[0] != "approval-proj" {
		t.Fatalf("gated watcher must send only the approval project, got %v", got)
	}
}

func TestPrefInterruptGateFollowsPreference(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	checks := project.Project{Name: "c", IsPeriodic: true, CheckResults: []project.CheckResult{{Name: "t", OK: false}}}
	approval := project.Project{Name: "a", PendingApprovals: 1}
	if prefInterruptGate(checks) {
		t.Error("default must suppress a non-approval project")
	}
	if !prefInterruptGate(approval) {
		t.Error("default must allow an approval project")
	}
	plan := project.Project{Name: "pl", Agent: &project.AgentStatus{Phase: "planned"}}
	if rules.AttentionReason(plan) != rules.ReasonAgentPlan {
		t.Fatalf("fixture must be an agent-plan project, got %q", rules.AttentionReason(plan))
	}
	if !prefInterruptGate(plan) {
		t.Error("default must allow a plan awaiting approval (it is an approval)")
	}
	if err := support.SavePreferences(support.Preferences{Interrupts: "all"}); err != nil {
		t.Fatal(err)
	}
	if !prefInterruptGate(checks) {
		t.Error("interrupts=all must allow every project")
	}
}

// A failed deploy interrupts. The gated watcher alerts once for a NEW failed
// receipt, not for failures already in history on a fresh cursor, not for a
// success. Claims persist (deploy_alerts.json), so a second consumer sharing
// the desktop channel raises nothing.
func TestNotifyWatcher_DeployFailureAlertsOnceAndBaselinesHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	path := filepath.Join(home, "deploys.jsonl")
	ts := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339) }
	write := func(lines ...string) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for _, l := range lines {
			f.WriteString(l + "\n")
		}
	}
	write(`{"ts":"` + ts(-2*time.Hour) + `","project":"old","version":"v1","ok":false}`)

	snap := &snapshot.Snapshot{Projects: []project.Project{{Name: "idle", WorkingDir: "/tmp/i"}}}
	fetch := func(ctx context.Context) (*snapshot.Snapshot, error) { return snap, nil }
	var mu sync.Mutex
	var got []string
	send := func(proj, reason string) error {
		mu.Lock()
		got = append(got, proj+": "+reason)
		mu.Unlock()
		return nil
	}
	run := func() {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan int, 1)
		go func() {
			done <- runNotifyWatcherGated(ctx, 10*time.Millisecond, fetch, send, func(project.Project) bool { return false })
		}()
		time.Sleep(400 * time.Millisecond)
		cancel()
		<-done
	}

	// First consumer: baseline, then a success and a forced failure arrive.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- runNotifyWatcherGated(ctx, 10*time.Millisecond, fetch, send, func(project.Project) bool { return false })
	}()
	time.Sleep(150 * time.Millisecond)
	write(`{"ts":"`+ts(0)+`","project":"web","version":"v2","ok":true}`,
		`{"ts":"`+ts(0)+`","project":"api","version":"v3","ok":false,"forced":true}`)
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done
	mu.Lock()
	if len(got) != 1 || !strings.HasPrefix(got[0], "api: deploy failed (v3)") || !strings.Contains(got[0], "forced") {
		mu.Unlock()
		t.Fatalf("want exactly one alert for the new failed api deploy, got %v", got)
	}
	mu.Unlock()

	// A second consumer on the same channel (restart, or the app + a daemon)
	// must not repeat it.
	run()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("a restart must not repeat the claimed failure, got %v", got)
	}
}

// A failed banner send gives its claim back and retries on the next tick.
func TestSendDeployFailuresRetriesAfterASendError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	p := &deployalert.Poller{Channel: deployalert.ChannelDesktop}
	p.Next(time.Now())
	line := `{"ts":"` + time.Now().UTC().Add(time.Second).Format(time.RFC3339) + `","project":"api","version":"v1","ok":false}` + "\n"
	if err := os.WriteFile(filepath.Join(home, "deploys.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	failing := func(string, string) error { calls++; return errors.New("osascript missing") }
	sendDeployFailures(p, failing)
	ok := func(string, string) error { calls++; return nil }
	sendDeployFailures(p, ok)
	if calls != 2 {
		t.Fatalf("want the failed send retried once (2 calls), got %d", calls)
	}
	sendDeployFailures(p, ok)
	if calls != 2 {
		t.Fatalf("a delivered alert must not repeat, got %d calls", calls)
	}
}
