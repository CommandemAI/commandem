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

func TestCommifyInt64(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{0, "0"},
		{7, "7"},
		{999, "999"},
		{1000, "1,000"},
		{12345, "12,345"},
		{100000, "100,000"},
		{1234567, "1,234,567"},
		{26485829, "26,485,829"},
		{11611411808, "11,611,411,808"},
	}
	for _, tc := range tests {
		if got := commifyInt64(tc.in); got != tc.want {
			t.Errorf("commifyInt64(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// isLoopback gates the `stream --listen` bind — a non-loopback host
// must NOT be treated as loopback (it would expose dispatch on the
// network). Security-relevant, so pin the behavior.
func TestIsLoopback(t *testing.T) {
	loop := []string{
		"127.0.0.1", "127.0.0.1:7337", "::1", "[::1]:7337",
		"localhost", "localhost:8080", "", "127.5.5.5",
	}
	for _, a := range loop {
		if !isLoopback(a) {
			t.Errorf("isLoopback(%q) = false, want true", a)
		}
	}
	notLoop := []string{
		"0.0.0.0", "0.0.0.0:7337", "192.168.1.10", "10.0.0.1:9000",
		"8.8.8.8", "example.com", "example.com:443",
	}
	for _, a := range notLoop {
		if isLoopback(a) {
			t.Errorf("isLoopback(%q) = true, want false", a)
		}
	}
}

// splitFocused promotes quiet projects with recent Claude activity to
// rows and keeps the rest collapsed; order within each group is the
// input order (status sorts upstream).
func TestSplitFocused(t *testing.T) {
	now := time.Date(2026, 5, 17, 12, 0, 0, 0, time.UTC)
	cl := func(name string, ago time.Duration) project.Project {
		return project.Project{Name: name, Claude: &project.ClaudeStatus{
			SessionCount: 1, LastActivity: now.Add(-ago)}}
	}
	quiet := []project.Project{
		cl("Polaris", 4*time.Minute),    // focused
		{Name: "a tester"},                // no claude -> rest
		cl("HearthSim", 12*time.Minute), // focused
		cl("Scrubber", 3*time.Hour),     // stale -> rest
	}
	focused, rest := splitFocused(quiet, now)

	gotF := []string{}
	for _, p := range focused {
		gotF = append(gotF, p.Name)
	}
	gotR := []string{}
	for _, p := range rest {
		gotR = append(gotR, p.Name)
	}
	if len(focused) != 2 || gotF[0] != "Polaris" || gotF[1] != "HearthSim" {
		t.Errorf("focused = %v, want [Polaris HearthSim]", gotF)
	}
	if len(rest) != 2 || gotR[0] != "a tester" || gotR[1] != "Scrubber" {
		t.Errorf("rest = %v, want [a tester Scrubber]", gotR)
	}

	// Nothing focused -> everything stays collapsed (prior behavior).
	allStale := []project.Project{{Name: "A"}, {Name: "B"}}
	f2, r2 := splitFocused(allStale, now)
	if len(f2) != 0 || len(r2) != 2 {
		t.Errorf("no-focus split = (%d,%d), want (0,2)", len(f2), len(r2))
	}
}
