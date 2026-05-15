package main

import (
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/rules"
)

func boolp(b bool) *bool { return &b }
func intp(i int) *int    { return &i }

func TestProjectStateSummary(t *testing.T) {
	tests := []struct {
		name string
		p    project.Project
		want string
	}{
		{"no check yet", project.Project{IsPeriodic: true}, "(no check yet)"},
		{"periodic ok", project.Project{IsPeriodic: true, CheckOK: boolp(true),
			CheckResults: []project.CheckResult{{Name: "a"}, {Name: "b"}}}, "OK (2 checks)"},
		{"periodic failing", project.Project{IsPeriodic: true, CheckOK: boolp(false),
			CheckResults: []project.CheckResult{{Name: "a", OK: true}, {Name: "b", OK: false}}},
			"FAILING 1/2: b"},
		{"error", project.Project{Error: "kaboom"}, "ERROR: kaboom"},
		{"running", project.Project{RunningPID: intp(42)}, "running pid=42"},
		{"finished", project.Project{LastCompletion: "run.log"}, "finished: run.log"},
		{"idle", project.Project{}, "idle"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectStateSummary(tc.p); got != tc.want {
				t.Errorf("projectStateSummary() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProjectStateSummary_RunningWithProgress(t *testing.T) {
	p := project.Project{
		RunningPID:     intp(7),
		ProgressDone:   intp(40),
		ProgressTotal:  intp(140),
		RunningElapsed: "01:23:45",
	}
	got := projectStateSummary(p)
	want := "running pid=7  40/140  elapsed=01:23:45"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMatchProject(t *testing.T) {
	projects := []project.Project{
		{Name: "Polaris"},
		{Name: "polaris-docs"},
		{Name: "Claimer"},
		{Name: "Berkeley Bot"},
	}
	tests := []struct {
		name, pattern string
		wantName      string // "" means expect nil
	}{
		{"exact case-sensitive", "Polaris", "Polaris"},
		{"unique prefix ci", "clai", "Claimer"},
		{"unique substring ci", "erkeley", "Berkeley Bot"},
		{"no match", "zzz", ""},
		{"ambiguous prefix returns nil", "pol", ""}, // Polaris + polaris-docs
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := matchProject(tc.pattern, projects)
			if tc.wantName == "" {
				if got != nil {
					t.Errorf("matchProject(%q) = %v, want nil", tc.pattern, got.Name)
				}
				return
			}
			if got == nil || got.Name != tc.wantName {
				t.Errorf("matchProject(%q) = %v, want %q", tc.pattern, got, tc.wantName)
			}
		})
	}
}

func TestIsMuted(t *testing.T) {
	now := time.Now()
	p := project.Project{
		Name:         "Foo",
		IsPeriodic:   true,
		CheckResults: []project.CheckResult{{Name: "build", OK: true}},
	}
	hash := rules.Hash(p)

	t.Run("snoozed until future", func(t *testing.T) {
		s := &State{Snoozed: map[string]SnoozeEntry{
			"Foo": {Until: now.Add(time.Hour)}}}
		muted, reason := isMuted(p, s, now)
		if !muted || reason != "snoozed" {
			t.Errorf("got (%v,%q), want (true,snoozed)", muted, reason)
		}
	})

	t.Run("snooze expired", func(t *testing.T) {
		s := &State{Snoozed: map[string]SnoozeEntry{
			"Foo": {Until: now.Add(-time.Hour)}}}
		if muted, _ := isMuted(p, s, now); muted {
			t.Error("expired snooze should not mute")
		}
	})

	t.Run("ack hash matches", func(t *testing.T) {
		s := &State{Acked: map[string]AckEntry{
			"Foo": {TS: now, Hash: hash}}}
		muted, reason := isMuted(p, s, now)
		if !muted || reason != "acked" {
			t.Errorf("got (%v,%q), want (true,acked)", muted, reason)
		}
	})

	t.Run("ack hash stale (state changed)", func(t *testing.T) {
		s := &State{Acked: map[string]AckEntry{
			"Foo": {TS: now, Hash: "deadbeef"}}}
		if muted, _ := isMuted(p, s, now); muted {
			t.Error("ack with mismatched hash should not mute")
		}
	})
}

func TestLogSlug(t *testing.T) {
	tests := []struct{ in, want string }{
		{"RunSmoke", "runsmoke"},
		{"Berkeley Bot", "berkeley-bot"},
		{"a/b.c", "a-b-c"},
		{"Stellar Research", "stellar-research"},
	}
	for _, tc := range tests {
		if got := logSlug(tc.in); got != tc.want {
			t.Errorf("logSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
