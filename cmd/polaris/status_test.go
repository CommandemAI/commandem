package main

import (
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/monitor"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/rules"
)

// --- projectStateSummary ---

func TestProjectStateSummary_PeriodicOK(t *testing.T) {
	ok := true
	p := project.Project{
		IsPeriodic: true,
		CheckOK:    &ok,
		CheckResults: []project.CheckResult{
			{Name: "lint", OK: true},
			{Name: "test", OK: true},
			{Name: "build", OK: true},
		},
	}
	got := projectStateSummary(p)
	want := "OK (3 checks)"
	if got != want {
		t.Errorf("projectStateSummary(periodic OK) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_PeriodicFailing(t *testing.T) {
	fail := false
	p := project.Project{
		IsPeriodic: true,
		CheckOK:    &fail,
		CheckResults: []project.CheckResult{
			{Name: "lint", OK: true},
			{Name: "test", OK: false},
			{Name: "build", OK: false},
		},
	}
	got := projectStateSummary(p)
	want := "FAILING 2/3: test, build"
	if got != want {
		t.Errorf("projectStateSummary(periodic FAILING) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_PeriodicNoCheckYet(t *testing.T) {
	p := project.Project{
		IsPeriodic: true,
		CheckOK:    nil,
	}
	got := projectStateSummary(p)
	want := "(no check yet)"
	if got != want {
		t.Errorf("projectStateSummary(periodic nil) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_LongRunRunning(t *testing.T) {
	pid := 42
	p := project.Project{
		RunningPID:     &pid,
		RunningElapsed: "3m12s",
	}
	got := projectStateSummary(p)
	want := "running pid=42  elapsed=3m12s"
	if got != want {
		t.Errorf("projectStateSummary(running) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_LongRunRunningWithProgress(t *testing.T) {
	pid := 99
	done, total := 7, 20
	p := project.Project{
		RunningPID:    &pid,
		ProgressDone:  &done,
		ProgressTotal: &total,
	}
	got := projectStateSummary(p)
	want := "running pid=99  7/20"
	if got != want {
		t.Errorf("projectStateSummary(running+progress) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_LongRunFinished(t *testing.T) {
	p := project.Project{
		LastCompletion: "2026-05-28T10:00:00Z",
	}
	got := projectStateSummary(p)
	want := "finished: 2026-05-28T10:00:00Z"
	if got != want {
		t.Errorf("projectStateSummary(finished) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_Error(t *testing.T) {
	p := project.Project{
		Error: "something broke",
	}
	got := projectStateSummary(p)
	want := "ERROR: something broke"
	if got != want {
		t.Errorf("projectStateSummary(error) = %q, want %q", got, want)
	}
}

func TestProjectStateSummary_Empty(t *testing.T) {
	p := project.Project{}
	got := projectStateSummary(p)
	want := "idle"
	if got != want {
		t.Errorf("projectStateSummary(empty) = %q, want %q", got, want)
	}
}

// Error takes precedence over running (Error is checked first in the
// non-periodic branch).
func TestProjectStateSummary_ErrorBeatsRunning(t *testing.T) {
	pid := 10
	p := project.Project{
		Error:      "process hung",
		RunningPID: &pid,
	}
	got := projectStateSummary(p)
	want := "ERROR: process hung"
	if got != want {
		t.Errorf("projectStateSummary(error+running) = %q, want %q", got, want)
	}
}

// --- latencyFromHistory ---

func TestLatencyFromHistory_Empty(t *testing.T) {
	ps := monitor.ProjectState{
		History: nil,
	}
	got := latencyFromHistory(ps)
	if got != 0 {
		t.Errorf("latencyFromHistory(empty) = %d, want 0", got)
	}
}

func TestLatencyFromHistory_Single(t *testing.T) {
	ps := monitor.ProjectState{
		History: []monitor.HistoryEntry{
			{Status: monitor.StatusUp, Latency: 42},
		},
	}
	got := latencyFromHistory(ps)
	if got != 42 {
		t.Errorf("latencyFromHistory(single) = %d, want 42", got)
	}
}

func TestLatencyFromHistory_Multiple(t *testing.T) {
	ps := monitor.ProjectState{
		History: []monitor.HistoryEntry{
			{Status: monitor.StatusUp, Latency: 100},
			{Status: monitor.StatusUp, Latency: 200},
			{Status: monitor.StatusDown, Latency: 350},
		},
	}
	got := latencyFromHistory(ps)
	if got != 350 {
		t.Errorf("latencyFromHistory(multiple) = %d, want 350 (most recent)", got)
	}
}

// --- attentionSet ---

func TestAttentionSet_Empty(t *testing.T) {
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	got := attentionSet(nil, state, time.Now())
	if len(got) != 0 {
		t.Errorf("attentionSet(nil) = %d entries, want 0", len(got))
	}
}

func TestAttentionSet_MixedBuckets(t *testing.T) {
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	now := time.Now()

	projects := []project.Project{
		// attention: has an error
		{Name: "broken", Error: "build failed"},
		// quiet: idle, nothing going on
		{Name: "chill"},
		// attention: periodic, checks failing
		{Name: "failing", IsPeriodic: true, CheckOK: boolPtr(false),
			CheckResults: []project.CheckResult{{Name: "lint", OK: false}}},
		// active: has a running pid
		{Name: "busy", RunningPID: intPtr(123)},
	}

	got := attentionSet(projects, state, now)

	if _, ok := got["broken"]; !ok {
		t.Error("attentionSet should include 'broken' (error -> attention)")
	}
	if _, ok := got["failing"]; !ok {
		t.Error("attentionSet should include 'failing' (periodic failing -> attention)")
	}
	if _, ok := got["chill"]; ok {
		t.Error("attentionSet should NOT include 'chill' (idle/quiet)")
	}
	if _, ok := got["busy"]; ok {
		t.Error("attentionSet should NOT include 'busy' (active, not attention)")
	}
	if len(got) != 2 {
		t.Errorf("attentionSet size = %d, want 2", len(got))
	}
}

func TestAttentionSet_AckedSuppressed(t *testing.T) {
	now := time.Now()
	errProject := project.Project{Name: "broken", Error: "build failed"}

	// Ack with the matching hash so it's suppressed.
	state := &State{
		Acked: map[string]AckEntry{
			"broken": {TS: now, Hash: rules.Hash(errProject)},
		},
		Snoozed: map[string]SnoozeEntry{},
	}

	projects := []project.Project{errProject}
	got := attentionSet(projects, state, now)

	if _, ok := got["broken"]; ok {
		t.Error("attentionSet should NOT include 'broken' (acked with matching hash)")
	}
	if len(got) != 0 {
		t.Errorf("attentionSet size = %d, want 0", len(got))
	}
}

func TestAttentionSet_SnoozedSuppressed(t *testing.T) {
	now := time.Now()
	state := &State{
		Acked: map[string]AckEntry{},
		Snoozed: map[string]SnoozeEntry{
			"broken": {Until: now.Add(time.Hour)}, // snoozed for 1 more hour
		},
	}

	projects := []project.Project{
		{Name: "broken", Error: "build failed"},
	}
	got := attentionSet(projects, state, now)

	if _, ok := got["broken"]; ok {
		t.Error("attentionSet should NOT include 'broken' (snoozed)")
	}
}

func TestAttentionSet_ExpiredSnoozeNotSuppressed(t *testing.T) {
	now := time.Now()
	state := &State{
		Acked: map[string]AckEntry{},
		Snoozed: map[string]SnoozeEntry{
			"broken": {Until: now.Add(-time.Hour)}, // snooze expired 1h ago
		},
	}

	projects := []project.Project{
		{Name: "broken", Error: "build failed"},
	}
	got := attentionSet(projects, state, now)

	if _, ok := got["broken"]; !ok {
		t.Error("attentionSet should include 'broken' (snooze expired)")
	}
}

func TestAttentionSet_AckedInvalidatedByStateChange(t *testing.T) {
	now := time.Now()
	// Ack was recorded against a different error string; the hash won't
	// match the current state, so the ack should be auto-invalidated.
	oldProject := project.Project{Name: "broken", Error: "old error"}
	state := &State{
		Acked: map[string]AckEntry{
			"broken": {TS: now, Hash: rules.Hash(oldProject)},
		},
		Snoozed: map[string]SnoozeEntry{},
	}

	projects := []project.Project{
		{Name: "broken", Error: "new error"},
	}
	got := attentionSet(projects, state, now)

	if _, ok := got["broken"]; !ok {
		t.Error("attentionSet should include 'broken' (ack invalidated by state change)")
	}
}

func TestAttentionSet_LastCompletionIsAttention(t *testing.T) {
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	projects := []project.Project{
		{Name: "done-job", LastCompletion: "2026-05-28T10:00:00Z"},
	}
	got := attentionSet(projects, state, time.Now())
	if _, ok := got["done-job"]; !ok {
		t.Error("attentionSet should include 'done-job' (finished long-run -> attention)")
	}
}

func TestAttentionSet_GHReviewIsAttention(t *testing.T) {
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	projects := []project.Project{
		{Name: "review-me", GH: &project.GHStatus{AwaitingMyReview: 2}},
	}
	got := attentionSet(projects, state, time.Now())
	if _, ok := got["review-me"]; !ok {
		t.Error("attentionSet should include 'review-me' (GH awaiting review -> attention)")
	}
}

func TestAttentionSet_AgentPlannedIsAttention(t *testing.T) {
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	projects := []project.Project{
		{Name: "agent-proj", Agent: &project.AgentStatus{Phase: "planned", Task: "refactor"}},
	}
	got := attentionSet(projects, state, time.Now())
	if _, ok := got["agent-proj"]; !ok {
		t.Error("attentionSet should include 'agent-proj' (agent planned -> attention)")
	}
}

// --- helpers ---

func boolPtr(b bool) *bool { return &b }
func intPtr(i int) *int    { return &i }
