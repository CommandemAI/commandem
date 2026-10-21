package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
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

// latencyFromHistory moved to internal/snapshot with the fetch pipeline;
// its tests live in internal/snapshot/snapshot_test.go.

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

func TestStreamSnapshotBucketAppliesAckAndSnoozeState(t *testing.T) {
	now := time.Now()
	acked := project.Project{Name: "acked", Error: "build failed"}
	changed := project.Project{Name: "changed", Error: "new failure"}
	snoozed := project.Project{Name: "snoozed", Error: "tests failed"}
	active := project.Project{Name: "active", RunningPID: intPtr(42)}
	state := &State{
		Acked: map[string]AckEntry{
			"acked":   {TS: now, Hash: rules.Hash(acked)},
			"changed": {TS: now, Hash: rules.Hash(project.Project{Name: "changed", Error: "old failure"})},
		},
		Snoozed: map[string]SnoozeEntry{
			"snoozed": {Until: now.Add(time.Hour)},
			"active":  {Until: now.Add(time.Hour)},
		},
	}

	var rows []projectWithBucket
	if err := json.Unmarshal(marshalProjectsWithBucket(
		[]project.Project{acked, changed, snoozed, active}, state, now), &rows); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range rows {
		got[row.Name] = row.Bucket
	}
	if got["acked"] != rules.BucketQuiet || got["snoozed"] != rules.BucketQuiet {
		t.Fatalf("muted attention buckets = %#v, want quiet", got)
	}
	if got["changed"] != rules.BucketAttention {
		t.Fatalf("changed ack bucket = %q, want attention", got["changed"])
	}
	if got["active"] != rules.BucketActive {
		t.Fatalf("active snoozed bucket = %q, want active", got["active"])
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

func TestStatusSummaryUsesCanonicalBucketsAndMuting(t *testing.T) {
	now := time.Now()
	acked := project.Project{Name: "acked", Error: "known failure"}
	state := &State{
		Acked: map[string]AckEntry{
			"acked": {TS: now, Hash: rules.Hash(acked)},
		},
		Snoozed: map[string]SnoozeEntry{
			"snoozed": {Until: now.Add(time.Hour)},
		},
		AttentionTimestamps: map[string]AttentionEntry{},
	}
	projects := []project.Project{
		{Name: "Zeta", Error: "failed"},
		{Name: "Alpha", Error: "failed"},
		acked,
		{Name: "snoozed", Error: "failed"},
		{Name: "active", RunningPID: intPtr(42)},
		{Name: "quiet"},
	}

	got := buildStatusSummaryJSON(projects, state, now, 0, true, 7)
	if got.Attention != 2 || got.Active != 1 || got.Quiet != 1 {
		t.Fatalf("summary counts = %+v, want attention=2 active=1 quiet=1", got)
	}
	if want := []string{"Alpha", "Zeta"}; !slices.Equal(got.AttentionProjects, want) {
		t.Fatalf("attention projects = %v, want %v", got.AttentionProjects, want)
	}
	if got.MutedAcked != 1 || got.MutedSnoozed != 1 || !got.StateAvailable {
		t.Fatalf("summary muting/state = %+v, want one each and available", got)
	}
	// ReviewTotal is a DIFFERENT count than Attention (see statusSummaryJSON's
	// doc comment) -- the caller-supplied review-queue size passes through
	// unmodified rather than being conflated with the project-attention count
	// buildStatusSummaryJSON derives itself.
	if got.ReviewTotal != 7 {
		t.Fatalf("review total = %d, want 7 (passed through, not derived from attention)", got.ReviewTotal)
	}
}

func TestStatusJSONCarriesSummaryAdditively(t *testing.T) {
	summary := statusSummaryJSON{
		Attention: 2, Active: 1, Quiet: 3,
		AttentionProjects: []string{"API", "Web"}, StateAvailable: true,
	}
	out, err := wrapStatusJSON(nil, nil, nil, nil, nil, summary)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Summary statusSummaryJSON `json:"summary"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.Summary.Attention != 2 || !slices.Equal(got.Summary.AttentionProjects, []string{"API", "Web"}) {
		t.Fatalf("status summary round trip = %+v", got.Summary)
	}

	legacy, err := wrapSourcesJSONWithFleet(nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(legacy, &top); err != nil {
		t.Fatal(err)
	}
	if _, exists := top["summary"]; exists {
		t.Fatal("shared frozen sources envelope unexpectedly gained status-only summary")
	}
}

func TestStatusSummaryInitializesFallbackStateMaps(t *testing.T) {
	state := &State{}
	got := buildStatusSummaryJSON(
		[]project.Project{{Name: "broken", Error: "failed"}},
		state, time.Now(), 0, false, 0,
	)
	if got.Attention != 1 || got.StateAvailable {
		t.Fatalf("fallback summary = %+v, want one attention and unavailable state", got)
	}
	if state.Acked == nil || state.Snoozed == nil || state.AttentionTimestamps == nil {
		t.Fatal("canonical bucketing left fallback state maps nil")
	}
}

// --- attention decay ---

func TestBucket_AttentionTimestampTracking(t *testing.T) {
	// A project entering attention should get a timestamp recorded.
	now := time.Now()
	state := &State{
		Acked:               map[string]AckEntry{},
		Snoozed:             map[string]SnoozeEntry{},
		AttentionTimestamps: map[string]AttentionEntry{},
	}

	projects := []project.Project{
		{Name: "broken", Error: "build failed"},
		{Name: "idle"},
	}

	attention, _, _, _, _ := bucket(projects, state, now)
	if len(attention) != 1 || attention[0].Name != "broken" {
		t.Fatalf("expected 'broken' in attention, got %v", attention)
	}

	// Verify timestamp was recorded.
	entry, ok := state.AttentionTimestamps["broken"]
	if !ok {
		t.Fatal("expected attention timestamp for 'broken'")
	}
	if entry.EnteredAt != now {
		t.Errorf("entered_at = %v, want %v", entry.EnteredAt, now)
	}
	if entry.Hash == "" {
		t.Error("expected non-empty hash in attention entry")
	}

	// idle project should NOT have a timestamp.
	if _, ok := state.AttentionTimestamps["idle"]; ok {
		t.Error("idle project should not have an attention timestamp")
	}
}

func TestBucket_AttentionTimestampClearedOnLeave(t *testing.T) {
	now := time.Now()
	state := &State{
		Acked:   map[string]AckEntry{},
		Snoozed: map[string]SnoozeEntry{},
		AttentionTimestamps: map[string]AttentionEntry{
			"recovered": {
				EnteredAt: now.Add(-1 * time.Hour),
				Hash:      "oldhash",
			},
		},
	}

	// Project is now idle (no error), so it should leave attention
	// and its timestamp should be cleared.
	projects := []project.Project{
		{Name: "recovered"},
	}

	_, _, quiet, _, _ := bucket(projects, state, now)
	if len(quiet) != 1 || quiet[0].Name != "recovered" {
		t.Fatalf("expected 'recovered' in quiet, got %v", quiet)
	}
	if _, ok := state.AttentionTimestamps["recovered"]; ok {
		t.Error("attention timestamp should be cleared when project leaves attention")
	}
}

func TestBucket_StaleAttentionAutoSnooze(t *testing.T) {
	// A project that has been in attention for >24h with unchanged hash
	// should be auto-snoozed.
	now := time.Now()
	errProj := project.Project{Name: "stale-proj", Error: "old error"}
	hash := rules.Hash(errProj)

	state := &State{
		Acked:   map[string]AckEntry{},
		Snoozed: map[string]SnoozeEntry{},
		AttentionTimestamps: map[string]AttentionEntry{
			"stale-proj": {
				EnteredAt: now.Add(-25 * time.Hour), // 25h ago
				Hash:      hash,
			},
		},
	}

	projects := []project.Project{errProj}

	attention, _, _, _, snoozed := bucket(projects, state, now)

	// Should NOT be in attention (auto-snoozed).
	for _, p := range attention {
		if p.Name == "stale-proj" {
			t.Error("stale-proj should have been auto-snoozed, but is in attention")
		}
	}

	// Should be counted as snoozed.
	if snoozed != 1 {
		t.Errorf("expected 1 snoozed, got %d", snoozed)
	}

	// Verify snooze entry was created.
	snz, ok := state.Snoozed["stale-proj"]
	if !ok {
		t.Fatal("expected snooze entry for stale-proj")
	}
	if snz.Until.Before(now) {
		t.Error("snooze until should be in the future")
	}
	if snz.Reason != "stale attention (auto-snoozed)" {
		t.Errorf("snooze reason = %q, want 'stale attention (auto-snoozed)'", snz.Reason)
	}

	// Attention timestamp should be cleared.
	if _, ok := state.AttentionTimestamps["stale-proj"]; ok {
		t.Error("attention timestamp should be cleared after auto-snooze")
	}
}

func TestBucket_HashChangeResetsDecayTimer(t *testing.T) {
	// If the project's hash changes while in attention, the timer resets.
	now := time.Now()
	state := &State{
		Acked:   map[string]AckEntry{},
		Snoozed: map[string]SnoozeEntry{},
		AttentionTimestamps: map[string]AttentionEntry{
			"evolving": {
				EnteredAt: now.Add(-20 * time.Hour),
				Hash:      "old-hash-value",
			},
		},
	}

	// Project has a different error now (different hash).
	projects := []project.Project{
		{Name: "evolving", Error: "new error"},
	}

	attention, _, _, _, _ := bucket(projects, state, now)

	// Should still be in attention (hash changed, so timer reset).
	if len(attention) != 1 || attention[0].Name != "evolving" {
		t.Fatalf("expected 'evolving' in attention after hash change")
	}

	// Timer should be reset to now.
	entry := state.AttentionTimestamps["evolving"]
	if entry.EnteredAt != now {
		t.Errorf("entered_at should be reset to now, got %v", entry.EnteredAt)
	}
}

// --- offline detection ---

func TestOfflineDetection_GHEmptyWithProjects(t *testing.T) {
	// When gh is on PATH but returns empty results for a non-trivial
	// project set, the snapshot should be marked offline.
	// This tests the detection logic condition directly.
	ghOnPath := true
	workingDirs := []string{"/a", "/b", "/c"}
	ghData := map[string]project.GHStatus{} // empty

	offline := ghOnPath && len(workingDirs) > 0 && len(ghData) == 0
	if !offline {
		t.Error("expected offline=true when gh on PATH, projects>0, gh data empty")
	}
}

func TestOfflineDetection_GHNotInstalled(t *testing.T) {
	// When gh is NOT on PATH, empty results are normal (not offline).
	ghOnPath := false
	workingDirs := []string{"/a", "/b"}
	ghData := map[string]project.GHStatus{}

	offline := ghOnPath && len(workingDirs) > 0 && len(ghData) == 0
	if offline {
		t.Error("expected offline=false when gh not on PATH")
	}
}

func TestOfflineDetection_GHHasData(t *testing.T) {
	// When gh returns data, we are not offline.
	ghOnPath := true
	workingDirs := []string{"/a"}
	ghData := map[string]project.GHStatus{
		"/a": {OpenPRs: 1},
	}

	offline := ghOnPath && len(workingDirs) > 0 && len(ghData) == 0
	if offline {
		t.Error("expected offline=false when gh returned data")
	}
}

func TestOfflineDetection_NoProjects(t *testing.T) {
	// With zero projects, empty gh data is normal (not offline).
	ghOnPath := true
	workingDirs := []string{}
	ghData := map[string]project.GHStatus{}

	offline := ghOnPath && len(workingDirs) > 0 && len(ghData) == 0
	if offline {
		t.Error("expected offline=false when no projects")
	}
}

// --- helpers ---

func boolPtr(b bool) *bool { return &b }
func intPtr(i int) *int    { return &i }

func TestSnapshotSig(t *testing.T) {
	a := []byte(`[{"name":"X"}]`)
	if snapshotSig(a, false) != string(a) {
		t.Error("sig should be the marshaled bytes when not offline")
	}
	if snapshotSig(a, false) == snapshotSig(a, true) {
		t.Error("offline flag must change the signature")
	}
	if snapshotSig(a, false) == snapshotSig([]byte(`[{"name":"Y"}]`), false) {
		t.Error("different projects must change the signature")
	}
	// The per-fetch fetched_at timestamp must NOT affect the signature
	// (else every fresh tick would defeat the dedup).
	s1 := snapshotSig([]byte(`[{"name":"X","git":{"fetched_at":"2026-06-11T18:46:03Z","dirty":true}}]`), false)
	s2 := snapshotSig([]byte(`[{"name":"X","git":{"fetched_at":"2026-06-11T18:46:09Z","dirty":true}}]`), false)
	if s1 != s2 {
		t.Error("fetched_at must be normalized out of the signature")
	}
	// But a real state change (the dirty flag) must still register.
	s3 := snapshotSig([]byte(`[{"name":"X","git":{"fetched_at":"2026-06-11T18:46:09Z","dirty":false}}]`), false)
	if s2 == s3 {
		t.Error("a real state change must change the signature")
	}
}

func TestShouldEmitSnapshot(t *testing.T) {
	now := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	st := streamState{snapSig: "S", snapAt: now}

	// Unchanged + within keepalive -> skip (the dedup win).
	if shouldEmitSnapshot("S", st, now.Add(3*time.Second)) {
		t.Error("identical snapshot within keepalive must be deduped")
	}
	// Changed -> emit.
	if !shouldEmitSnapshot("S2", st, now.Add(3*time.Second)) {
		t.Error("changed snapshot must emit")
	}
	// Unchanged but past keepalive -> emit (watchdog floor).
	if !shouldEmitSnapshot("S", st, now.Add(snapshotKeepalive+time.Second)) {
		t.Error("keepalive floor must force an emit")
	}
}
