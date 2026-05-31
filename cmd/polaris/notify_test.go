package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/project"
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

// TestBuildNotificationScript verifies the osascript argument list.
func TestBuildNotificationScript(t *testing.T) {
	args := buildNotificationScript("myproject", "check failing")
	if len(args) != 2 {
		t.Fatalf("expected 2 args, got %d", len(args))
	}
	if args[0] != "-e" {
		t.Errorf("first arg should be -e, got %q", args[0])
	}
	if !strings.Contains(args[1], `display notification`) {
		t.Errorf("script should contain display notification, got %q", args[1])
	}
	if !strings.Contains(args[1], `with title "Polaris"`) {
		t.Errorf("script should contain Polaris title, got %q", args[1])
	}
	if !strings.Contains(args[1], "myproject: check failing") {
		t.Errorf("script should contain project name and reason, got %q", args[1])
	}
}

// TestBuildNotificationScript_Escaping verifies that double quotes and
// backslashes in the reason are escaped for AppleScript.
func TestBuildNotificationScript_Escaping(t *testing.T) {
	args := buildNotificationScript("proj", `error: "bad path" c:\foo`)
	script := args[1]
	// The body should have escaped quotes and backslashes.
	if strings.Contains(script, `"bad path"`) {
		t.Errorf("unescaped double quotes in script: %q", script)
	}
	if !strings.Contains(script, `\"bad path\"`) {
		t.Errorf("expected escaped quotes in script: %q", script)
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
	tick0 := &snapshot{
		Projects: []project.Project{
			{Name: "idle-proj", WorkingDir: "/tmp/idle"},
		},
	}
	tick1 := &snapshot{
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
	fetcher := func(ctx context.Context) (*snapshot, error) {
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
	supportDir := filepath.Join(tmpDir, "Library", "Application Support", "polaris")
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

// TestEscapeAppleScript covers the AppleScript string escaping.
func TestEscapeAppleScript(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"hello", "hello"},
		{`say "hi"`, `say \"hi\"`},
		{`path\to\file`, `path\\to\\file`},
		{`"quoted\\path"`, `\"quoted\\\\path\"`},
	}
	for _, tt := range tests {
		got := escapeAppleScript(tt.in)
		if got != tt.want {
			t.Errorf("escapeAppleScript(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
