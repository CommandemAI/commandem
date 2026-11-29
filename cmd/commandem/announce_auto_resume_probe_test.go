package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
)

// Mission m-e0113534: the post-reset usage probe is bounded (one per two
// minutes, five per episode), spawns detached through an injected spawner in
// tests, and never makes the gate ready on its own.

func probeFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("POLARIS_SUPPORT_DIR", "")
	return root
}

func staleReader(at time.Time) announce.GateReader {
	return func(context.Context, string, string) (announce.GateObservation, error) {
		return announce.GateObservation{Agent: "claude", Account: "default", ObservedAt: at}, nil
	}
}

func TestAutoResumeProbeSpawnsOncePerCooldown(t *testing.T) {
	probeFixture(t)
	reset := time.Now().Add(-time.Minute)
	b := announce.AutoResumeBinding{Episode: "e1", Account: "default", ResetAt: reset}
	spawns := 0
	clock := time.Now()
	reader := autoResumeProbingReader(staleReader(reset.Add(-time.Hour)), b,
		func(account string) error { spawns++; return nil }, func() time.Time { return clock })
	if _, err := reader(context.Background(), "claude", "default"); err != nil || spawns != 1 {
		t.Fatalf("first check: spawns=%d err=%v", spawns, err)
	}
	clock = clock.Add(time.Minute)
	reader(context.Background(), "claude", "default")
	if spawns != 1 {
		t.Fatalf("probe ran inside the cooldown: spawns=%d", spawns)
	}
	clock = clock.Add(2 * time.Minute)
	reader(context.Background(), "claude", "default")
	if spawns != 2 {
		t.Fatalf("probe did not run after the cooldown: spawns=%d", spawns)
	}
}

func TestAutoResumeProbeSixthAttemptIsExhausted(t *testing.T) {
	root := probeFixture(t)
	path := filepath.Join(root, "p.json")
	now := time.Now()
	spawns := 0
	var status string
	for i := 0; i < 6; i++ {
		status, _ = autoResumeProbeDecision(path, "default", "e1", now.Add(time.Duration(i)*3*time.Minute), func() error { spawns++; return nil })
	}
	if status != "exhausted" || spawns != 5 {
		t.Fatalf("status=%s spawns=%d", status, spawns)
	}
	if status, _ := autoResumeProbeDecision(path, "default", "e2", now.Add(time.Hour), func() error { spawns++; return nil }); status != "spawned" {
		t.Fatalf("a new episode must get its own budget: %s", status)
	}
}

func TestAutoResumeProbeSkippedBeforeResetFreshReadingAndOtherAgents(t *testing.T) {
	probeFixture(t)
	spawn := func(string) error { t.Fatal("must not spawn"); return nil }
	now := time.Now()
	future := announce.AutoResumeBinding{Episode: "e", ResetAt: now.Add(time.Hour)}
	autoResumeProbingReader(staleReader(now.Add(-time.Hour)), future, spawn, time.Now)(context.Background(), "claude", "default")
	past := announce.AutoResumeBinding{Episode: "e", ResetAt: now.Add(-time.Minute)}
	autoResumeProbingReader(staleReader(now), past, spawn, time.Now)(context.Background(), "claude", "default")
	autoResumeProbingReader(staleReader(now.Add(-time.Hour)), past, spawn, time.Now)(context.Background(), "codex", "default")
}

func TestAutoResumeProbeFailureLeavesGateHeldAndLogsWithoutText(t *testing.T) {
	root := probeFixture(t)
	reset := time.Now().Add(-time.Minute)
	b := announce.AutoResumeBinding{Episode: "e9", Account: "default", ResetAt: reset}
	missing := errors.New("no account-bound Claude usage observation")
	base := func(context.Context, string, string) (announce.GateObservation, error) {
		return announce.GateObservation{Agent: "claude", Account: "default"}, missing
	}
	_, err := autoResumeProbingReader(base, b, func(string) error { return errors.New("boom") }, time.Now)(context.Background(), "claude", "default")
	if err == nil {
		t.Fatal("a failed probe must leave the usage unreadable")
	}
	log, rerr := os.ReadFile(filepath.Join(root, "auto_resume.log"))
	if rerr != nil || !strings.Contains(string(log), `"probe":"spawn_failed"`) || !strings.Contains(string(log), `"episode":"e9"`) {
		t.Fatalf("log=%q err=%v", log, rerr)
	}
}

// Two limited chats on one account alternate episodes. The cooldown is per
// account, so the second episode must not spawn inside the first's window,
// and each episode keeps its own cap.
func TestAutoResumeProbeTwoEpisodesOneAccountShareCooldown(t *testing.T) {
	root := probeFixture(t)
	path := filepath.Join(root, "p.json")
	now := time.Now()
	spawns := 0
	sp := func() error { spawns++; return nil }
	for i, ep := range []string{"eA", "eB", "eA", "eB"} {
		autoResumeProbeDecision(path, "acct", ep, now.Add(time.Duration(i)*10*time.Second), sp)
	}
	if spawns != 1 {
		t.Fatalf("spawns inside 2 minutes = %d, want 1", spawns)
	}
	// Past the cooldown each episode still counts attempts separately.
	for i := 0; i < 10; i++ {
		ep := []string{"eA", "eB"}[i%2]
		autoResumeProbeDecision(path, "acct", ep, now.Add(time.Duration(i+1)*3*time.Minute), sp)
	}
	if spawns != 10 { // eA spent one attempt earlier, so its fifth loop attempt is capped
		t.Fatalf("spawns=%d, want 10", spawns)
	}
	if st, _ := autoResumeProbeDecision(path, "acct", "eA", now.Add(time.Hour), sp); st != "exhausted" {
		t.Fatalf("eA should be exhausted after 5 attempts, got %s", st)
	}
	// A different account has its own cooldown.
	if st, _ := autoResumeProbeDecision(path, "other", "eA", now.Add(time.Hour), sp); st != "spawned" {
		t.Fatalf("other account: %s", st)
	}
}

func TestAutoResumeProbeStateSchemaAndCorruption(t *testing.T) {
	root := probeFixture(t)
	path := filepath.Join(root, "p.json")
	now := time.Now()
	spawn := func() error { return nil }
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"accounts":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, _ := autoResumeProbeDecision(path, "a", "e", now, spawn); st != "state_newer" {
		t.Fatalf("newer schema must not be rewritten: %s", st)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "99") {
		t.Fatal("newer-schema file was rewritten")
	}
	os.WriteFile(path, []byte("{not json"), 0o600)
	if st, _ := autoResumeProbeDecision(path, "a", "e", now, spawn); st != "spawned" {
		t.Fatalf("corrupt file reads as empty: %s", st)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatal("corrupt file not quarantined")
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"schema_version":1`) {
		t.Fatalf("state not stamped: %s", b)
	}
}
