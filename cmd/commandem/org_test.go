package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/teamboard"
	"github.com/CommandemAI/commandem/internal/teamclient"
)

const orgManifest = `name = "demo"

[[mission]]
id = "m-aaaaaaaa"
title = "Ship the thing"
status = "now"
note = "PRIVATE-NOTE-MARKER"

[[mission.task]]
title = "first"
done = true

[[mission.task]]
id = "t-ask1"
title = "Pick the vendor"
state = "ask"
step_kind = "decision"
ask_excerpt = "PRIVATE-EXCERPT-MARKER"
`

func writeOrgProject(t *testing.T, extra string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(orgManifest+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOrgBoardProjectsOnlyAllowedFields(t *testing.T) {
	dir := writeOrgProject(t, "")
	board, _, err := orgBoardFor(dir, teamboard.Titles, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(board)
	if strings.Contains(string(raw), "PRIVATE-") {
		t.Fatalf("notes or excerpts reached the board: %s", raw)
	}
	m := board.Missions[0]
	if m.ID != "m-aaaaaaaa" || m.Title != "Ship the thing" || m.TasksDone != 1 || m.TasksTotal != 2 || m.OpenSteps != 1 || m.Steps[0].Title != "Pick the vendor" {
		t.Fatalf("unexpected projection: %+v", m)
	}
	states, _, err := orgBoardFor(dir, teamboard.States, false, nil, nil)
	if err != nil || states.Missions[0].Title != "" || states.Missions[0].Steps[0].Title != "" {
		t.Fatalf("level states must carry no titles: %+v %v", states, err)
	}
}

func TestOrgBoardRefusesRestrictedProjects(t *testing.T) {
	for _, extra := range []string{"\n[privacy]\nclassification = \"restricted\"\n", "\n[privacy]\nrestricted_paths = [\"secrets/\"]\n"} {
		if _, _, err := orgBoardFor(writeOrgProject(t, extra), teamboard.Titles, false, nil, nil); err == nil {
			t.Fatalf("a restricted project must not be shareable (%q)", extra)
		}
	}
}

func TestOrgOnlyReadVerbsRunUnattended(t *testing.T) {
	want := map[string]bool{"status": true, "ls": true, "board": true, "push": true, "pull": true}
	if len(orgReadOnlyVerbs) != len(want) {
		t.Fatalf("read-only verbs changed: %v", orgReadOnlyVerbs)
	}
	for v := range want {
		if !orgReadOnlyVerbs[v] {
			t.Fatalf("%s must run unattended", v)
		}
	}
}

func TestOrgRunsUseTheRunPrivacyField(t *testing.T) {
	now := time.Now().UTC()
	mk := func(id, project, privacy string) *agents.AgentRun {
		r := &agents.AgentRun{RunID: id, Project: project, Phase: "done", Kind: "autopilot", Agent: "claude", Model: "sonnet",
			StartedAt: now.Add(-time.Hour), EndedAt: now.Add(-time.Minute)}
		r.MissionID, r.BaseProject, r.Privacy = "m-aaaaaaaa", project, privacy
		return r
	}
	runs := orgRunInputs([]*agents.AgentRun{
		mk("r-standard", "demo", agents.PrivacyStandard), mk("r-strict", "demo", agents.PrivacyStrict),
		mk("r-incognito", "demo", agents.PrivacyIncognito), mk("r-unknown", "demo", ""), mk("r-other", "elsewhere", agents.PrivacyStandard),
	}, "demo", map[string]float64{"r-standard": 2.5})
	board, _, err := orgBoardFor(writeOrgProject(t, ""), teamboard.Titles, true, nil, runs)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range board.Runs {
		ids = append(ids, r.RunID)
	}
	if len(ids) != 2 || !(ids[0] == "r-standard" || ids[1] == "r-standard") || strings.Contains(strings.Join(ids, ","), "incognito") ||
		strings.Contains(strings.Join(ids, ","), "unknown") || strings.Contains(strings.Join(ids, ","), "other") {
		t.Fatalf("only standard and strict runs of this project belong on the board: %v", ids)
	}
	for _, r := range board.Runs {
		if r.RunID == "r-standard" && (r.CostUSD == nil || *r.CostUSD != 2.5 || r.MissionRef != "m-aaaaaaaa" || r.State != "done") {
			t.Fatalf("standard run projected wrong: %+v", r)
		}
		if r.RunID == "r-strict" && r.CostUSD != nil {
			t.Fatalf("a strict run never shares spend: %+v", r)
		}
	}
	// With spend off no cost leaves the Mac.
	off, _, _ := orgBoardFor(writeOrgProject(t, ""), teamboard.Titles, false, nil, runs)
	for _, r := range off.Runs {
		if r.CostUSD != nil {
			t.Fatalf("spend is off but a cost was shared: %+v", r)
		}
	}
}

func TestOrgRemoveSummaryWarnsWhenRotationIsSkipped(t *testing.T) {
	skipped := orgRemoveSummary(&teamclient.RemoveResult{Email: "b@example.com", RotationPending: true}, "acme")
	if !strings.Contains(skipped, "Warning") || !strings.Contains(skipped, "commandem org rotate acme") {
		t.Fatalf("a skipped rotation must warn and name the next step: %q", skipped)
	}
	done := orgRemoveSummary(&teamclient.RemoveResult{Email: "b@example.com", Rotated: true, RotatedEpoch: 3}, "acme")
	if strings.Contains(done, "Warning") || !strings.Contains(done, "epoch 3") {
		t.Fatalf("a rotated removal must not warn: %q", done)
	}
}

func TestShowRecoveryOnceNeedsTheConfirmationAndErases(t *testing.T) {
	const code = "SYNTH-AAAA-BBBB"
	var out strings.Builder
	if !showRecoveryOnce(&out, bufio.NewReader(strings.NewReader("nope\nstored\n")), code) {
		t.Fatal("typing stored must confirm")
	}
	if !strings.Contains(out.String(), code) || !strings.Contains(out.String(), "password manager") || !strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("the code, the guidance and the erase sequence are required: %q", out.String())
	}
	out.Reset()
	if showRecoveryOnce(&out, bufio.NewReader(strings.NewReader("")), code) {
		t.Fatal("a closed input must not count as confirmed")
	}
	if strings.Contains(out.String(), "\x1b[") {
		t.Fatal("an unconfirmed view must not erase")
	}
}

func TestRecoveryStorageFailureNeverCarriesTheCode(t *testing.T) {
	const code = "SYNTH-AAAA-BBBB"
	f, err := os.CreateTemp(t.TempDir(), "r")
	if err != nil {
		t.Fatal(err)
	}
	f.Close() // writing to a closed handle fails
	werr := fillRecoveryFile(f, code)
	if werr == nil {
		t.Fatal("a failed write must be reported")
	}
	msg := recoveryStorageFailed("ws-1", werr)
	if strings.Contains(msg, code) || !strings.Contains(msg, "WAS created") || !strings.Contains(msg, "no verb") {
		t.Fatalf("honest message without the code expected: %s", msg)
	}
}
