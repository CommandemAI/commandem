package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// seedDirectiveSyncProject registers one project (a real git-ish dir with no
// CLAUDE.md yet, so it starts out of date) under a temp HOME's registry.
func seedDirectiveSyncProject(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "init", dir, "--name", name); code != 0 {
		t.Fatalf("init %s failed: %s", name, out)
	}
	if code, out := execVerb(t, "add", dir); code != 0 {
		t.Fatalf("add %s failed: %s", name, out)
	}
	return dir
}

// captureSender is a notifySender test double recording every call.
type captureSender struct {
	calls []string
}

func (c *captureSender) send(project, reason string) error {
	c.calls = append(c.calls, project+": "+reason)
	return nil
}

// TestCheckDirectiveSyncOffDoesNothing: directive_sync=off must never
// notify, apply, or write any state, even with an out-of-date project.
func TestCheckDirectiveSyncOffDoesNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := seedDirectiveSyncProject(t, "offproj")
	prefs, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	prefs.DirectiveSync = "off"
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}

	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync: %v", err)
	}
	if len(cs.calls) != 0 {
		t.Fatalf("send called %d times under off, want 0: %v", len(cs.calls), cs.calls)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("off mode must never write CLAUDE.md")
	}
}

// TestCheckDirectiveSyncAskNotifiesOnceThenDedupes: the default "ask" mode
// raises exactly ONE notification for an out-of-date project, and a
// repeated tick against the SAME directive state (nothing changed) must
// not notify again -- the episode-dedup contract.
func TestCheckDirectiveSyncAskNotifiesOnceThenDedupes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	seedDirectiveSyncProject(t, "askproj")
	// default pref is "ask"; no explicit set needed.

	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync (1st): %v", err)
	}
	if len(cs.calls) != 1 {
		t.Fatalf("send called %d times, want exactly 1: %v", len(cs.calls), cs.calls)
	}

	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync (2nd): %v", err)
	}
	if len(cs.calls) != 1 {
		t.Fatalf("send called %d times after a repeat tick with no change, want still 1: %v", len(cs.calls), cs.calls)
	}
}

// TestCheckDirectiveSyncAutoAppliesAndLogsActivity: "auto" mode writes the
// managed block directly (no notification) and records an informational
// activity event instead.
func TestCheckDirectiveSyncAutoAppliesAndLogsActivity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := seedDirectiveSyncProject(t, "autoproj")
	prefs, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	prefs.DirectiveSync = "auto"
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}

	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync: %v", err)
	}
	if len(cs.calls) != 0 {
		t.Fatalf("send called %d times under auto, want 0 (no notification): %v", len(cs.calls), cs.calls)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Fatalf("auto mode did not write CLAUDE.md: %v", err)
	}
	logPath := support.Path("directive_sync.jsonl")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("directive_sync.jsonl not written: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("directive_sync.jsonl is empty")
	}
}

// TestCheckDirectiveSyncNoProjectsIsQuiet: an empty registry must never
// error or notify.
func TestCheckDirectiveSyncNoProjectsIsQuiet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync: %v", err)
	}
	if len(cs.calls) != 0 {
		t.Fatalf("send called %d times with no registered projects, want 0", len(cs.calls))
	}
}
