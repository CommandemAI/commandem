package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type ownedReminderFixture struct{ root, home, owner, manifest, registration string }

func ownedReminderIsolate(t *testing.T) ownedReminderFixture {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, "project")
	supportDir := filepath.Join(home, "support")
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": supportDir, "POLARIS_HOME": "", "XDG_DATA_HOME": filepath.Join(home, "xdg"), "LOCALAPPDATA": filepath.Join(home, "appdata"), "APPDATA": filepath.Join(home, "appdata"), "COMMANDEM_NO_DOTENV": "1", "POLARIS_NO_DOTENV": "1", "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "", "COMMANDEM_CHAT_AGENT": "codex", "COMMANDEM_COLOR": "never", "NO_COLOR": "1"} {
		t.Setenv(k, v)
	}
	emptyBin := filepath.Join(home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", emptyBin)
	f := ownedReminderFixture{root: root, home: home, owner: filepath.Join(root, ".commandem", "agents", "reviewer.toml"), manifest: filepath.Join(root, "commandem.toml"), registration: filepath.Join(registry.Dir(), "fixture.toml")}
	ownedReminderWrite(t, f.owner, `schema = "commandem.agent"
version = 1
name = "Reviewer"
slug = "reviewer"
system = "Review local fixture contracts."
`)
	ownedReminderWrite(t, f.manifest, `name = "Fixture"
[[mission]]
id = "m-fixture"
title = "Fixture contract"
status = "now"
`)
	ownedReminderWrite(t, f.registration, fmt.Sprintf("name = \"Fixture\"\nworking_dir = %q\n", root))
	return f
}

func ownedReminderWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func ownedReminderCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()
	code := 0
	if runErr != nil {
		code = 2
		var e *exitErr
		if errors.As(runErr, &e) {
			code = e.code
		}
	}
	read := func(f *os.File) string {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return code, read(out), read(stderr)
}

func ownedReminderCreate(t *testing.T, mission string) Reminder {
	t.Helper()
	args := []string{"reminders", "Fixture", "--add", "Review fixture expiry", "--owner", "reviewer", "--at", time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "--json"}
	if mission != "" {
		args = append(args, "--mission", mission)
	}
	code, out, stderr := ownedReminderCLI(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("create code=%d out=%q stderr=%q", code, out, stderr)
	}
	var envelope struct {
		Reminder Reminder `json:"reminder"`
		Next     string   `json:"next"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Reminder.ID == "" || envelope.Reminder.Owner != "reviewer" || envelope.Next != "commandem reminders --include-owned --json" || strings.Contains(out, "project_root") {
		t.Fatal("creation identity/discovery/private projection invalid")
	}
	return envelope.Reminder
}

func TestOwnedRemindersCLIExplicitListingAndCancellation(t *testing.T) {
	ownedReminderIsolate(t)
	code, before, stderr := ownedReminderCLI(t, "reminders", "--json")
	if code != 0 || stderr != "" {
		t.Fatal("legacy baseline refused")
	}
	code, humanBefore, _ := ownedReminderCLI(t, "reminders")
	if code != 0 {
		t.Fatal("legacy text baseline refused")
	}
	r := ownedReminderCreate(t, "m-fixture")
	code, after, stderr := ownedReminderCLI(t, "reminders", "--json")
	if code != 0 || stderr != "" || before != after {
		t.Fatal("owned reminder changed legacy JSON rows/shape")
	}
	code, humanAfter, _ := ownedReminderCLI(t, "reminders")
	if code != 0 || humanBefore != humanAfter {
		t.Fatal("owned reminder changed default human output")
	}
	code, out, stderr := ownedReminderCLI(t, "reminders", "--include-owned", "--json")
	if code != 0 || stderr != "" {
		t.Fatal("owned listing refused")
	}
	var env struct {
		Rows  []Reminder `json:"reminders"`
		Count int        `json:"count"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Count != 1 || len(env.Rows) != 1 || env.Rows[0].ID != r.ID || env.Rows[0].State != agentreminders.Pending || env.Rows[0].Mission != "m-fixture" {
		t.Fatalf("owned rows=%+v err=%v", env, err)
	}
	code, _, stderr = ownedReminderCLI(t, "reminders", "--disable", r.ID)
	if code != 0 || stderr != "" {
		t.Fatal("owned cancel refused")
	}
	code, out, _ = ownedReminderCLI(t, "reminders", "--include-owned", "--json")
	if code != 0 || !strings.Contains(out, `"state": "cancelled"`) {
		t.Fatal("cancelled row is not discoverable")
	}
}

func TestOwnedRemindersCLIFocusAndSnoozePreserved(t *testing.T) {
	ownedReminderIsolate(t)
	now := time.Now()
	if err := saveState(&State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{"Fixture": {Until: now.Add(time.Hour)}}}); err != nil {
		t.Fatal(err)
	}
	if err := saveFocus(&FocusState{Project: "Fixture", Started: now, DurationMinutes: 25}); err != nil {
		t.Fatal(err)
	}
	ownedReminderCreate(t, "")
	code, out, stderr := ownedReminderCLI(t, "reminders", "--json")
	if code != 0 || stderr != "" {
		t.Fatal("legacy rows refused")
	}
	var env struct {
		Rows []Reminder `json:"reminders"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Rows) != 2 || env.Rows[0].ID != "focus" || env.Rows[1].ID != "snooze:Fixture" {
		t.Fatalf("legacy rows changed: %+v", env.Rows)
	}
	for _, row := range env.Rows {
		b, _ := json.Marshal(row)
		if bytes.Contains(b, []byte(`"owner"`)) || bytes.Contains(b, []byte(`"state"`)) {
			t.Fatal("new fields leaked onto legacy row")
		}
	}
	if code, _, _ := ownedReminderCLI(t, "reminders", "--disable", "focus"); code != 0 {
		t.Fatal("focus disable changed")
	}
	if code, _, _ := ownedReminderCLI(t, "reminders", "--disable", "snooze:Fixture"); code != 0 {
		t.Fatal("snooze disable changed")
	}
	code, out, _ = ownedReminderCLI(t, "reminders", "--json")
	if code != 0 || !strings.Contains(out, `"count": 0`) {
		t.Fatal("legacy disable left rows")
	}
}

func TestOwnedRemindersCLIIngressRefusalsDoNotCreateStore(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"missing_project", []string{"--add", "Due", "--owner", "reviewer", "--at", "2099-01-01T00:00:00Z"}},
		{"missing_owner", []string{"Fixture", "--add", "Due", "--at", "2099-01-01T00:00:00Z"}},
		{"unknown_owner", []string{"Fixture", "--add", "Due", "--owner", "missing", "--at", "2099-01-01T00:00:00Z"}},
		{"missing_mission", []string{"Fixture", "--add", "Due", "--owner", "reviewer", "--mission", "m-missing", "--at", "2099-01-01T00:00:00Z"}},
		{"unknown_project", []string{"Missing", "--add", "Due", "--owner", "reviewer", "--at", "2099-01-01T00:00:00Z"}},
		{"bad_time", []string{"Fixture", "--add", "Due", "--owner", "reviewer", "--at", "tomorrow"}},
		{"past", []string{"Fixture", "--add", "Due", "--owner", "reviewer", "--at", "2000-01-01T00:00:00Z"}},
		{"blank_text", []string{"Fixture", "--add", " ", "--owner", "reviewer", "--at", "2099-01-01T00:00:00Z"}},
		{"new_line", []string{"Fixture", "--add", "line\nbreak", "--owner", "reviewer", "--at", "2099-01-01T00:00:00Z"}},
		{"conflicting_disable", []string{"Fixture", "--add", "Due", "--owner", "reviewer", "--at", "2099-01-01T00:00:00Z", "--disable", "focus"}},
		{"conflicting_include", []string{"Fixture", "--add", "Due", "--owner", "reviewer", "--at", "2099-01-01T00:00:00Z", "--include-owned"}},
		{"owner_without_add", []string{"--owner", "reviewer"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ownedReminderIsolate(t)
			code, _, _ := ownedReminderCLI(t, append([]string{"reminders"}, tc.args...)...)
			if code == 0 {
				t.Fatal("invalid creation admitted")
			}
			if _, err := os.Stat(support.Path("owned_reminders.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("refusal created reminder state")
			}
		})
	}
}

func TestOwnedRemindersOwnershipIsRecheckedBeforeDelivery(t *testing.T) {
	for _, change := range []string{"owner", "mission", "project"} {
		t.Run(change, func(t *testing.T) {
			f := ownedReminderIsolate(t)
			ownedReminderCreate(t, "m-fixture")
			switch change {
			case "owner":
				if err := os.Remove(f.owner); err != nil {
					t.Fatal(err)
				}
			case "mission":
				ownedReminderWrite(t, f.manifest, "name = \"Fixture\"\n")
			case "project":
				if err := os.Remove(f.registration); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			s := agentreminders.Default()
			result, err := s.DeliverDue(time.Now().Add(2*time.Hour), ownedReminderOwnership, func(agentreminders.Reminder) error { calls++; return nil })
			if err != nil || calls != 0 || result.Failed != 1 {
				t.Fatalf("missing %s sent: %+v calls=%d err=%v", change, result, calls, err)
			}
			rows, err := s.List()
			if err != nil || rows[0].State != agentreminders.Failed || rows[0].Reason == "" {
				t.Fatal("ownership refusal not retained")
			}
		})
	}
}

func TestOwnedReminderWatcherDeliversDueWithInjectedReceiver(t *testing.T) {
	ownedReminderIsolate(t)
	r := ownedReminderCreate(t, "m-fixture")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var project, body string
	runOwnedReminderWatcher(ctx, time.Hour, agentreminders.Default(), ownedReminderOwnership, func(p, b string) error { project, body = p, b; cancel(); return nil }, func() time.Time { return time.Now().Add(2 * time.Hour) })
	if project != "Fixture" || body != "Reminder from reviewer (m-fixture): "+r.Label {
		t.Fatalf("wrong receiver payload %q %q", project, body)
	}
	rows, err := agentreminders.Default().List()
	if err != nil || rows[0].State != agentreminders.Delivered {
		t.Fatal("watcher did not retain delivered result")
	}
}

func TestOwnedReminderWatcherCancellationLeavesNextDuePending(t *testing.T) {
	ownedReminderIsolate(t)
	ownedReminderCreate(t, "m-fixture")
	ownedReminderCreate(t, "m-fixture")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	calls := 0
	runOwnedReminderWatcher(ctx, time.Hour, agentreminders.Default(), ownedReminderOwnership, func(string, string) error { calls++; cancel(); return nil }, func() time.Time { return time.Now().Add(2 * time.Hour) })
	rows, err := agentreminders.Default().List()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]int{}
	for _, r := range rows {
		states[r.State]++
		if r.State == agentreminders.Pending && r.ClaimedAt != nil {
			t.Error("pending remainder acquired a claim")
		}
	}
	if calls != 1 || states[agentreminders.Delivered] != 1 || states[agentreminders.Pending] != 1 || len(states) != 2 {
		t.Fatalf("shutdown consumed an unsent due reminder: calls=%d states=%v", calls, states)
	}
}
