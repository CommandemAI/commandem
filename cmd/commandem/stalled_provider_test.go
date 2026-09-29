package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

func TestStalledProviderProfilesPreserveAccountIdentity(t *testing.T) {
	now := time.Date(2026, 9, 29, 14, 0, 0, 0, time.UTC)
	workingDir := filepath.Clean("/repo/commandem")
	snap := &snapshot.Snapshot{Projects: []project.Project{{Name: "Commandem", WorkingDir: workingDir}}}
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	profiles := []stalledProfileIndex{
		{Source: "codex", Account: "default", Index: stalledIndex{workingDir: {ID: "codex-default", Last: now.Add(-2 * time.Hour)}}},
		{Source: "codex", Account: "work", Index: stalledIndex{workingDir: {ID: "codex-work", Last: now.Add(-3 * time.Hour)}}},
		{Source: "gemini", Account: "team", Index: stalledIndex{workingDir: {ID: "gemini-team", Last: now.Add(-4 * time.Hour)}}},
	}

	got := collectStalledProfileIndexes(snap, state, now, time.Hour, profiles)
	if len(got) != 3 {
		t.Fatalf("stalled rows = %#v", got)
	}
	want := []struct{ source, account, session string }{
		{"codex", "default", "codex-default"},
		{"codex", "work", "codex-work"},
		{"gemini", "team", "gemini-team"},
	}
	for i, row := range got {
		if row.Source != want[i].source || row.Account != want[i].account || row.SessionID != want[i].session {
			t.Fatalf("row %d = %#v, want %#v", i, row, want[i])
		}
		if row.Owned {
			t.Fatalf("external archive reported owned: %#v", row)
		}
		if row.Account != "default" && !strings.Contains(row.Suggestion, "--account "+row.Account) {
			t.Fatalf("named Profile missing from adoption command: %q", row.Suggestion)
		}
	}
}

func TestStalledLocalSessionIsVisibleAndAdoptOnly(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	workingDir := t.TempDir()
	if err := localchat.Append(workingDir, "local-session", "user", "continue the task"); err != nil {
		t.Fatal(err)
	}
	sessions, err := localchat.ListSessionInfo(workingDir)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("local fixture sessions=%#v err=%v", sessions, err)
	}
	now := sessions[0].LastActivity.Add(2 * time.Hour)
	snap := &snapshot.Snapshot{Projects: []project.Project{{Name: "Local Project", WorkingDir: workingDir}}}
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}

	got := collectStalledLocal(snap, state, now, time.Hour)
	if len(got) != 1 {
		t.Fatalf("stalled local rows = %#v", got)
	}
	row := got[0]
	if row.Source != "local" || row.Account != "default" || row.SessionID != "local-session" || row.Owned {
		t.Fatalf("local row = %#v", row)
	}
	if !strings.Contains(row.Suggestion, "--agent local") {
		t.Fatalf("local adoption command = %q", row.Suggestion)
	}
}

func TestStalledProviderProfilesRespectIdleWindow(t *testing.T) {
	now := time.Date(2026, 9, 29, 14, 0, 0, 0, time.UTC)
	workingDir := filepath.Clean("/repo/commandem")
	snap := &snapshot.Snapshot{Projects: []project.Project{{Name: "Commandem", WorkingDir: workingDir}}}
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	profiles := []stalledProfileIndex{
		{Source: "codex", Account: "fresh", Index: stalledIndex{workingDir: {ID: "fresh", Last: now.Add(-30 * time.Minute)}}},
		{Source: "gemini", Account: "expired", Index: stalledIndex{workingDir: {ID: "expired", Last: now.Add(-25 * time.Hour)}}},
	}
	if got := collectStalledProfileIndexes(snap, state, now, time.Hour, profiles); len(got) != 0 {
		t.Fatalf("outside-window sessions must stay absent: %#v", got)
	}
}

func TestCollectStalledAgentsScansConfiguredNamedProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	if err := os.MkdirAll(os.Getenv("HOME"), 0o700); err != nil {
		t.Fatal(err)
	}
	profile, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	workingDir := filepath.Join(root, "repo")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(profile.Home, "sessions", "2026", "09", "29", "rollout-named.jsonl")
	if err := os.MkdirAll(filepath.Dir(archive), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"cwd":` + strconv.Quote(workingDir) + `,"id":"named-session"}}` + "\n"
	if err := os.WriteFile(archive, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 29, 14, 0, 0, 0, time.UTC)
	if err := os.Chtimes(archive, now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	snap := &snapshot.Snapshot{Projects: []project.Project{{Name: "Commandem", WorkingDir: workingDir}}}
	state := &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}

	got := collectStalledAgents(snap, state, now)
	for _, row := range got {
		if row.Source == "codex" && row.Account == "work" && row.SessionID == "named-session" {
			return
		}
	}
	t.Fatalf("configured named Profile session absent: %#v", got)
}
