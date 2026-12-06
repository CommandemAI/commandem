package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestAdmiralAlertsDismissSnoozeRestoreAndHidden is the CLI contract for
// episode holds: dismiss hides only the current episode, a gap starts a new
// one, snooze expires by time, and restore shows the same episode again.
func TestAdmiralAlertsDismissSnoozeRestoreAndHidden(t *testing.T) {
	ownerStepFixture(t)
	writeWake := func(age time.Duration) {
		t.Helper()
		dir := filepath.Join(support.Dir(), admiral.StateDirName)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		state := admiral.StateFile{Alert: admiral.AlertConfig{WakesPerHour: 1}}
		for range 2 {
			state.Wakes = append(state.Wakes, admiral.WakeStamp{
				At: at.Add(-age), Triggers: []string{rules.TriggerIdleLaneReadyWork},
			})
		}
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeWake(time.Minute)
	holdPath := filepath.Join(support.Dir(), admiral.StateDirName, "alert_holds.json")

	type row struct {
		ID        string `json:"id"`
		Condition string `json:"condition"`
		Subject   string `json:"subject"`
		Episode   string `json:"episode"`
		State     string `json:"state"`
		Until     string `json:"until"`
	}
	type listWire struct {
		AdmiralAlerts struct {
			HiddenCount int             `json:"hidden_count"`
			Alerts      json.RawMessage `json:"alerts"`
		} `json:"admiral_alerts"`
	}
	parseList := func(out string) (int, []row) {
		t.Helper()
		var wire listWire
		if err := json.Unmarshal([]byte(out), &wire); err != nil {
			t.Fatalf("list json: %v\n%s", err, out)
		}
		body := bytes.TrimSpace(wire.AdmiralAlerts.Alerts)
		if len(body) == 0 || body[0] != '[' {
			t.Fatalf("alerts must be a JSON array, got %s", out)
		}
		var raws []json.RawMessage
		if err := json.Unmarshal(body, &raws); err != nil {
			t.Fatal(err)
		}
		var rows []row
		if err := json.Unmarshal(body, &rows); err != nil {
			t.Fatal(err)
		}
		for _, raw := range raws {
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(raw, &keys); err != nil {
				t.Fatal(err)
			}
			episode, ok := keys["episode"]
			if !ok || len(episode) == 0 || episode[0] != '"' {
				t.Fatalf("episode must be a JSON string, got %s", raw)
			}
			if _, ok := keys["until"]; !ok {
				t.Fatalf("until must be present, got %s", raw)
			}
		}
		return wire.AdmiralAlerts.HiddenCount, rows
	}

	code, out, stderr := ownedReminderCLI(t, "admiral", "alerts", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list: exit %d stderr %q\n%s", code, stderr, out)
	}
	hiddenCount, rows := parseList(out)
	if hiddenCount != 0 || len(rows) != 1 {
		t.Fatalf("want one active alert and nothing hidden, got count %d rows %+v\n%s", hiddenCount, rows, out)
	}
	got := rows[0]
	id := admiral.AlertEpisodeID("wake-frequency", "lookout", "1")
	if got.ID != id || got.Condition != "wake-frequency" || got.Subject != "lookout" || got.Episode != "1" || got.State != admiral.HoldActive || got.Until != "" {
		t.Fatalf("active row: %+v", got)
	}
	before, err := os.ReadFile(holdPath)
	if err != nil {
		t.Fatal(err)
	}

	refuse := func(key string) {
		t.Helper()
		t.Setenv(key, "1")
		code, _, stderr := ownedReminderCLI(t, "admiral", "alerts", "--dismiss", id, "--json")
		if code != 1 || !strings.Contains(stderr, "refused") {
			t.Fatalf("%s dismiss: exit %d stderr %q", key, code, stderr)
		}
		after, err := os.ReadFile(holdPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatalf("%s dismiss rewrote the hold file", key)
		}
		t.Setenv(key, "")
	}
	refuse("COMMANDEM_AGENT_RUN")
	refuse("COMMANDEM_PLUGIN")

	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list after refusal: exit %d stderr %q", code, stderr)
	}
	hiddenCount, rows = parseList(out)
	if hiddenCount != 0 || len(rows) != 1 || rows[0].State != admiral.HoldActive || rows[0].ID != id {
		t.Fatalf("refusal should leave the episode active, got %+v hidden %d", rows, hiddenCount)
	}

	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--dismiss", id, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("dismiss: exit %d stderr %q\n%s", code, stderr, out)
	}
	var action struct {
		AdmiralAlerts row `json:"admiral_alerts"`
	}
	if err := json.Unmarshal([]byte(out), &action); err != nil {
		t.Fatalf("action json: %v\n%s", err, out)
	}
	if action.AdmiralAlerts.ID != id || action.AdmiralAlerts.State != admiral.HoldDismissed || action.AdmiralAlerts.Until != "" {
		t.Fatalf("dismiss result: %+v", action.AdmiralAlerts)
	}
	var actionKeys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &actionKeys); err != nil {
		t.Fatal(err)
	}
	var inner map[string]json.RawMessage
	if err := json.Unmarshal(actionKeys["admiral_alerts"], &inner); err != nil {
		t.Fatal(err)
	}
	if _, ok := inner["alerts"]; ok {
		t.Fatalf("action result must not be an alerts list: %s", out)
	}

	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("active after dismiss: exit %d stderr %q", code, stderr)
	}
	hiddenCount, rows = parseList(out)
	for _, item := range rows {
		if item.ID == id {
			t.Fatalf("dismissed episode still active: %+v", rows)
		}
	}
	if hiddenCount < 1 {
		t.Fatalf("hidden_count %d, want at least 1", hiddenCount)
	}
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--hidden", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("hidden: exit %d stderr %q", code, stderr)
	}
	_, hiddenRows := parseList(out)
	if len(hiddenRows) != 1 || hiddenRows[0].ID != id || hiddenRows[0].State != admiral.HoldDismissed || hiddenRows[0].Episode != "1" {
		t.Fatalf("hidden row: %+v", hiddenRows)
	}

	code, out, stderr = ownedReminderCLI(t, "admiral", "steps", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("steps: exit %d stderr %q\n%s", code, stderr, out)
	}
	var steps struct {
		Queue struct {
			Alerts      json.RawMessage `json:"alerts"`
			HiddenCount int             `json:"hidden_count"`
			Hidden      []row           `json:"hidden"`
		} `json:"admiral_steps"`
	}
	if err := json.Unmarshal([]byte(out), &steps); err != nil {
		t.Fatal(err)
	}
	alertsRaw := bytes.TrimSpace(steps.Queue.Alerts)
	if len(alertsRaw) == 0 || alertsRaw[0] != '[' {
		t.Fatalf("steps alerts must stay an array: %s", steps.Queue.Alerts)
	}
	var visible []admiral.LiveAlert
	if err := json.Unmarshal(steps.Queue.Alerts, &visible); err != nil {
		t.Fatal(err)
	}
	for _, alert := range visible {
		if alert.ID == id || alert.Kind == "wake-frequency" {
			t.Fatalf("dismissed alert still in steps: %+v", visible)
		}
	}
	if steps.Queue.HiddenCount < 1 {
		t.Fatalf("steps hidden_count %d", steps.Queue.HiddenCount)
	}

	writeWake(2 * time.Hour)
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("gap list: exit %d stderr %q\n%s", code, stderr, out)
	}
	hiddenCount, rows = parseList(out)
	if hiddenCount != 0 || len(rows) != 0 {
		t.Fatalf("a gap should drop the closed episode, got hidden %d rows %+v", hiddenCount, rows)
	}
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--hidden", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("gap hidden: exit %d stderr %q", code, stderr)
	}
	hiddenCount, rows = parseList(out)
	if hiddenCount != 0 || len(rows) != 0 {
		t.Fatalf("closed episode should leave hidden empty, got %+v", rows)
	}

	writeWake(time.Minute)
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("new episode: exit %d stderr %q\n%s", code, stderr, out)
	}
	hiddenCount, rows = parseList(out)
	id2 := admiral.AlertEpisodeID("wake-frequency", "lookout", "2")
	if hiddenCount != 0 || len(rows) != 1 || rows[0].ID != id2 || rows[0].Episode != "2" || rows[0].State != admiral.HoldActive {
		t.Fatalf("new episode should show, got hidden %d rows %+v", hiddenCount, rows)
	}
	if rows[0].ID == id {
		t.Fatal("new episode reused the dismissed id")
	}

	lower := time.Now().Add(15 * time.Minute)
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--snooze", id2, "--for", "15m", "--json")
	upper := time.Now().Add(15 * time.Minute)
	if code != 0 || stderr != "" {
		t.Fatalf("snooze: exit %d stderr %q\n%s", code, stderr, out)
	}
	if err := json.Unmarshal([]byte(out), &action); err != nil {
		t.Fatal(err)
	}
	until, err := time.Parse(time.RFC3339, action.AdmiralAlerts.Until)
	if err != nil {
		t.Fatal(err)
	}
	if action.AdmiralAlerts.ID != id2 || action.AdmiralAlerts.State != admiral.HoldSnoozed || until.Before(lower.Add(-2*time.Second)) || until.After(upper.Add(2*time.Second)) {
		t.Fatalf("snooze result %s, window %s .. %s", action.AdmiralAlerts.Until, lower.Format(time.RFC3339), upper.Format(time.RFC3339))
	}
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--hidden", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("snoozed hidden: exit %d stderr %q", code, stderr)
	}
	_, hiddenRows = parseList(out)
	if len(hiddenRows) != 1 || hiddenRows[0].ID != id2 || hiddenRows[0].State != admiral.HoldSnoozed || hiddenRows[0].Episode != "2" {
		t.Fatalf("snoozed row: %+v", hiddenRows)
	}

	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--restore", id2, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("restore: exit %d stderr %q\n%s", code, stderr, out)
	}
	if err := json.Unmarshal([]byte(out), &action); err != nil {
		t.Fatal(err)
	}
	if action.AdmiralAlerts.ID != id2 || action.AdmiralAlerts.State != admiral.HoldActive || action.AdmiralAlerts.Until != "" {
		t.Fatalf("restore result: %+v", action.AdmiralAlerts)
	}
	code, out, stderr = ownedReminderCLI(t, "admiral", "alerts", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list after restore: exit %d stderr %q", code, stderr)
	}
	_, rows = parseList(out)
	if len(rows) != 1 || rows[0].ID != id2 || rows[0].Episode != "2" || rows[0].State != admiral.HoldActive {
		t.Fatalf("restored list: %+v", rows)
	}
	code, out, stderr = ownedReminderCLI(t, "admiral", "steps", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("steps after restore: exit %d stderr %q", code, stderr)
	}
	if err := json.Unmarshal([]byte(out), &steps); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(steps.Queue.Alerts, &visible); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, alert := range visible {
		if alert.ID == id2 && alert.Kind == "wake-frequency" {
			found = true
		}
	}
	if !found {
		t.Fatalf("restored alert missing from steps: %+v", visible)
	}

	code, _, stderr = ownedReminderCLI(t, "admiral", "alerts", "--snooze", id2, "--for", "2h")
	if code != 2 || (!strings.Contains(stderr, "tomorrow") && !strings.Contains(stderr, "15m")) {
		t.Fatalf("--for 2h: exit %d stderr %q", code, stderr)
	}
	code, _, stderr = ownedReminderCLI(t, "admiral", "status", "--dismiss", "x")
	if code != 2 {
		t.Fatalf("status --dismiss: exit %d stderr %q", code, stderr)
	}
	code, _, stderr = ownedReminderCLI(t, "admiral", "alerts", "--dismiss", id2, "--hidden")
	if code != 2 {
		t.Fatalf("combined flags: exit %d stderr %q", code, stderr)
	}

	info, err := os.Stat(holdPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o, want 0600", info.Mode().Perm())
	}
	body, err := os.ReadFile(holdPath)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Schema != 1 {
		t.Fatalf("schema %d", saved.Schema)
	}
}
