package main

// Per-check acknowledge (`commandem ack <pattern> --check <name>`): see
// CLAUDE.md's "Per-check acknowledge for known failing health checks"
// roadmap Mission. Trigger: a project whose check_command deliberately
// reports a known, triaged failure on a fixed cadence (Exampleapp's hourly
// patch-status check, pending a human reviewing upstream data) can't be
// dismissed without muting the WHOLE project via the existing project-level
// ack -- which also hides a genuinely NEW failure, since rules.Hash folds
// only check name:ok, never the message. These tests exercise the two new
// pieces end to end at the cmd/commandem layer: applyCheckAcks (the pure
// state.json -> project.CheckResult.Acknowledged stamp) and cmdAckCheck
// (the CLI side that writes/clears a CheckAckEntry). See
// internal/rules/rules_test.go for the Bucket/Suggest-level coverage (how
// Acknowledged changes attention) and test/e2e/checkack_test.go for the
// full blackbox round-trip through the real binary.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// setupHome points HOME at a fresh temp dir and pre-creates the commandem
// support dir, so mutateState's cross-process lock file has somewhere to
// open (otherwise it degrades to an unlocked write with a logged warning --
// harmless here, but noisy).
func setupHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		t.Fatal(err)
	}
}

func failingCheckProject(name, checkName, msg string) project.Project {
	ok := false
	return project.Project{
		Name: name, IsPeriodic: true, CheckOK: &ok,
		CheckResults: []project.CheckResult{
			{Name: checkName, OK: false, Msg: msg},
			{Name: "other", OK: true},
		},
	}
}

func TestApplyCheckAcks_UnchangedMessageStaysAcked(t *testing.T) {
	now := time.Now()
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	s := &State{CheckAcked: map[string]map[string]CheckAckEntry{
		"exampleapp": {"patch-status": {TS: now, Hash: hashCheckMsg("pending upstream review")}},
	}}

	got := applyCheckAcks(p, s, now)
	if got.AcknowledgedCount != 1 || len(got.AcknowledgedChecks) != 1 || got.AcknowledgedChecks[0] != "patch-status" {
		t.Fatalf("AcknowledgedChecks/Count = %v/%d, want [patch-status]/1", got.AcknowledgedChecks, got.AcknowledgedCount)
	}
	var found bool
	for _, c := range got.CheckResults {
		if c.Name == "patch-status" {
			found = true
			if !c.Acknowledged {
				t.Error("patch-status.Acknowledged = false, want true (message unchanged)")
			}
		}
	}
	if !found {
		t.Fatal("patch-status missing from CheckResults")
	}
	// Re-running on the SAME (unchanged) message keeps it acked -- applying
	// twice is idempotent.
	again := applyCheckAcks(got, s, now)
	if again.AcknowledgedCount != 1 {
		t.Errorf("second applyCheckAcks pass: AcknowledgedCount = %d, want 1 (idempotent)", again.AcknowledgedCount)
	}
}

func TestApplyCheckAcks_ChangedMessageResurfaces(t *testing.T) {
	now := time.Now()
	// Acked against an OLD message; the project's CURRENT message differs.
	p := failingCheckProject("exampleapp", "patch-status", "a brand new failure")
	s := &State{CheckAcked: map[string]map[string]CheckAckEntry{
		"exampleapp": {"patch-status": {TS: now, Hash: hashCheckMsg("the originally triaged message")}},
	}}

	got := applyCheckAcks(p, s, now)
	if got.AcknowledgedCount != 0 || len(got.AcknowledgedChecks) != 0 {
		t.Fatalf("AcknowledgedChecks/Count = %v/%d, want none (message changed)", got.AcknowledgedChecks, got.AcknowledgedCount)
	}
	for _, c := range got.CheckResults {
		if c.Name == "patch-status" && c.Acknowledged {
			t.Error("patch-status.Acknowledged = true, want false (message changed since ack)")
		}
	}
}

func TestApplyCheckAcks_ExpiryResurfaces(t *testing.T) {
	now := time.Now()
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	past := now.Add(-time.Hour)
	s := &State{CheckAcked: map[string]map[string]CheckAckEntry{
		"exampleapp": {"patch-status": {TS: now.Add(-2 * time.Hour), Hash: hashCheckMsg("pending upstream review"), Expiry: &past}},
	}}

	got := applyCheckAcks(p, s, now)
	if got.AcknowledgedCount != 0 {
		t.Fatalf("AcknowledgedCount = %d, want 0 (expiry has passed)", got.AcknowledgedCount)
	}
}

func TestApplyCheckAcks_NotYetExpiredStaysAcked(t *testing.T) {
	now := time.Now()
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	future := now.Add(time.Hour)
	s := &State{CheckAcked: map[string]map[string]CheckAckEntry{
		"exampleapp": {"patch-status": {TS: now, Hash: hashCheckMsg("pending upstream review"), Expiry: &future}},
	}}

	got := applyCheckAcks(p, s, now)
	if got.AcknowledgedCount != 1 {
		t.Fatalf("AcknowledgedCount = %d, want 1 (expiry not yet reached)", got.AcknowledgedCount)
	}
}

func TestApplyCheckAcks_AnotherFailingCheckStillUnacknowledged(t *testing.T) {
	now := time.Now()
	ok := false
	p := project.Project{
		Name: "exampleapp", IsPeriodic: true, CheckOK: &ok,
		CheckResults: []project.CheckResult{
			{Name: "patch-status", OK: false, Msg: "pending upstream review"},
			{Name: "build", OK: false, Msg: "compile error"},
		},
	}
	s := &State{CheckAcked: map[string]map[string]CheckAckEntry{
		"exampleapp": {"patch-status": {TS: now, Hash: hashCheckMsg("pending upstream review")}},
	}}

	got := applyCheckAcks(p, s, now)
	if got.AcknowledgedCount != 1 || got.AcknowledgedChecks[0] != "patch-status" {
		t.Fatalf("expected only patch-status acknowledged, got %v", got.AcknowledgedChecks)
	}
	for _, c := range got.CheckResults {
		if c.Name == "build" && c.Acknowledged {
			t.Error("build.Acknowledged = true, want false (never acked)")
		}
	}
}

func TestApplyCheckAcks_NoOpWithoutState(t *testing.T) {
	now := time.Now()
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	s := &State{CheckAcked: map[string]map[string]CheckAckEntry{}}
	got := applyCheckAcks(p, s, now)
	if got.AcknowledgedCount != 0 || len(got.AcknowledgedChecks) != 0 {
		t.Errorf("expected no-op with no per-check acks, got count=%d checks=%v", got.AcknowledgedCount, got.AcknowledgedChecks)
	}
}

// --- cmdAckCheck (the CLI side: write / clear) ---------------------------

func TestCmdAckCheck_SetAndClear(t *testing.T) {
	setupHome(t)
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")

	if code := cmdAckCheck(&p, "patch-status", "", false, false); code != 0 {
		t.Fatalf("cmdAckCheck set exit = %d, want 0", code)
	}
	s, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := s.CheckAcked["exampleapp"]["patch-status"]
	if !ok {
		t.Fatal("expected a CheckAcked entry for exampleapp/patch-status")
	}
	if entry.Hash != hashCheckMsg("pending upstream review") {
		t.Errorf("entry.Hash = %q, want hash of the current message", entry.Hash)
	}
	if entry.Expiry != nil {
		t.Errorf("entry.Expiry = %v, want nil (no --for given)", entry.Expiry)
	}

	if code := cmdAckCheck(&p, "patch-status", "", false, true); code != 0 {
		t.Fatalf("cmdAckCheck clear exit = %d, want 0", code)
	}
	s2, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.CheckAcked["exampleapp"]["patch-status"]; ok {
		t.Error("expected CheckAcked entry removed after --clear")
	}
	if _, ok := s2.CheckAcked["exampleapp"]; ok {
		t.Error("expected the now-empty project-level map removed after --clear (no orphan empty map)")
	}
}

func TestCmdAckCheck_ClearOnUnackedChecksIsNoop(t *testing.T) {
	setupHome(t)
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	if code := cmdAckCheck(&p, "patch-status", "", false, true); code != 0 {
		t.Fatalf("clear-without-ack exit = %d, want 0 (a no-op, not an error)", code)
	}
}

func TestCmdAckCheck_UnknownCheckNameErrors(t *testing.T) {
	setupHome(t)
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	if code := cmdAckCheck(&p, "no-such-check", "", false, false); code != 2 {
		t.Fatalf("unknown check name exit = %d, want 2 (usage error)", code)
	}
	s, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.CheckAcked) != 0 {
		t.Error("an unknown check name must not write any state")
	}
}

func TestCmdAckCheck_ForSetsFutureExpiry(t *testing.T) {
	setupHome(t)
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	if code := cmdAckCheck(&p, "patch-status", "1h", true, false); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	s, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	entry := s.CheckAcked["exampleapp"]["patch-status"]
	if entry.Expiry == nil {
		t.Fatal("expected a non-nil expiry with --for 1h")
	}
	if !entry.Expiry.After(time.Now()) {
		t.Errorf("expiry %v should be in the future", entry.Expiry)
	}
}

func TestCmdAckCheck_InvalidForDurationErrors(t *testing.T) {
	setupHome(t)
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	if code := cmdAckCheck(&p, "patch-status", "not-a-duration", true, false); code != 2 {
		t.Fatalf("exit = %d, want 2 (invalid duration is a usage error)", code)
	}
}

// --- state.json: additive field, schema ceiling honored ------------------

// TestStateRoundTrip_OlderSchemaFileMissingCheckAcked proves state.json
// evolution stayed additive-only: a file written by a binary BEFORE this
// feature (no "check_acked" key at all) loads cleanly, and the new field
// round-trips alongside the untouched old ones once written.
func TestStateRoundTrip_OlderSchemaFileMissingCheckAcked(t *testing.T) {
	setupHome(t)
	older := `{"schema_version":1,"acked":{"legacy-app":{"ts":"2026-01-01T00:00:00Z","hash":"deadbeef"}},"snoozed":{}}`
	if err := os.MkdirAll(filepath.Dir(statePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath(), []byte(older), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := loadState()
	if err != nil {
		t.Fatalf("loadState on an older-schema file (no check_acked key) errored: %v", err)
	}
	if s.CheckAcked == nil || len(s.CheckAcked) != 0 {
		t.Fatalf("CheckAcked = %#v, want an initialized empty map", s.CheckAcked)
	}
	if _, ok := s.Acked["legacy-app"]; !ok {
		t.Fatal("pre-existing whole-project ack entry was lost on load")
	}

	// Write a per-check ack through the normal path, then verify the
	// OLDER field (Acked) and the NEW field (CheckAcked) BOTH round-trip.
	p := failingCheckProject("exampleapp", "patch-status", "pending upstream review")
	if code := cmdAckCheck(&p, "patch-status", "", false, false); code != 0 {
		t.Fatalf("cmdAckCheck exit = %d, want 0", code)
	}
	raw, err := os.ReadFile(statePath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "legacy-app") {
		t.Error("whole-project ack entry did not survive the round-trip")
	}
	if !strings.Contains(string(raw), "check_acked") || !strings.Contains(string(raw), "patch-status") {
		t.Error("the new check_acked field is missing from the written file")
	}

	s2, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s2.Acked["legacy-app"]; !ok {
		t.Error("legacy-app ack entry lost after the per-check ack write")
	}
	if _, ok := s2.CheckAcked["exampleapp"]["patch-status"]; !ok {
		t.Error("exampleapp/patch-status per-check ack entry missing after reload")
	}
}
