package main

import (
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/agents"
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

// Bucket focus-promotion (focused project -> active, never quiet) is
// covered by internal/rules TestBucketFocusPromotion; splitFocused
// was removed as obsolete (focused projects never reach the quiet
// slice now).

func TestDequeueQueueLine(t *testing.T) {
	// First runnable line returned trimmed; that exact line removed,
	// everything else byte-preserved (comments/blanks kept).
	in := "# header\n\n  job one  \njob two\n"
	item, rest, ok := dequeueQueueLine(in)
	if !ok || item != "job one" {
		t.Fatalf("item=%q ok=%v want \"job one\" true", item, ok)
	}
	if rest != "# header\n\njob two\n" {
		t.Errorf("rest=%q (comment/blank must survive, only the consumed line gone)", rest)
	}

	// Second call drains the next entry.
	item2, rest2, ok2 := dequeueQueueLine(rest)
	if !ok2 || item2 != "job two" {
		t.Fatalf("second: item=%q ok=%v", item2, ok2)
	}
	// Now only comment+blank remain -> nothing runnable.
	if _, r, ok := dequeueQueueLine(rest2); ok {
		t.Errorf("empty-of-runnable should be ok=false, got rest=%q", r)
	}

	// Empty content and comments-only are both "nothing queued",
	// content returned unchanged.
	for _, c := range []string{"", "\n\n", "# only\n#comments\n"} {
		if _, r, ok := dequeueQueueLine(c); ok || r != c {
			t.Errorf("non-runnable %q: ok=%v r=%q", c, ok, r)
		}
	}
}

func TestShorten(t *testing.T) {
	if got := shorten("hello", 60); got != "hello" {
		t.Errorf("short string changed: %q", got)
	}
	if got := shorten("line one\nline two", 60); got != "line one line two" {
		t.Errorf("newlines must collapse: %q", got)
	}
	long := shorten("abcdefghij", 5)
	if []rune(long)[len([]rune(long))-1] != '…' || len([]rune(long)) != 5 {
		t.Errorf("want 5 runes ending in ellipsis, got %q", long)
	}
}

func TestOldestQueued(t *testing.T) {
	base := time.Now().UTC()
	mk := func(id string, ph agents.Phase, off time.Duration) *agents.AgentRun {
		return &agents.AgentRun{RunID: id, Phase: ph, EnqueuedAt: base.Add(off)}
	}
	runs := []*agents.AgentRun{
		mk("c", agents.Queued, 3*time.Second),
		mk("done", agents.Done, -time.Hour),     // ignored: not queued
		mk("a", agents.Queued, 1*time.Second),   // earliest queued -> picked
		mk("plan", agents.Planning, -time.Hour), // ignored: in-flight
		mk("b", agents.Queued, 2*time.Second),
	}
	got := oldestQueued(runs)
	if got == nil || got.RunID != "a" {
		t.Fatalf("FIFO pick wrong: got %v", got)
	}
	if oldestQueued([]*agents.AgentRun{mk("x", agents.Done, 0)}) != nil {
		t.Error("no queued runs must yield nil")
	}
	if oldestQueued(nil) != nil {
		t.Error("empty must yield nil")
	}
}
