package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestAdmiralObservesWriteWindowsOutsideSquadrons(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "lookout-coordination-support")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state}
	const project = "fixture-active"
	const mission = project + "@m-12345678"
	const holder = "fde24cdc-55af-41c0-889b-480ad0c03890"
	const private = "lookout-private-fixture-marker"
	tokenHash := strings.Repeat("b", 64)
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Fatal("cannot establish the fixture process birth")
	}
	put := func(path string, value any) {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		announceLanesBinaryWrite(t, filepath.Join(state, path), string(raw))
	}

	// No squadron is created, and the holder's chat belongs to a workbench
	// while the hold blocks writes to the base project.
	writeLane := func(birth string) {
		put("chat_processes.json", []map[string]any{{
			"pid": pid, "lstart": birth, "project": "fixture-workbench", "agent": "codex",
			"session_id": holder, "state": "busy", "preview": private,
		}})
	}
	writeLane(birth)
	now := time.Now().UTC()
	for _, fixture := range []struct {
		project string
		state   string
		expiry  time.Time
	}{
		{project, "held", now.Add(time.Hour)},
		{"fixture-expired", "held", now.Add(-time.Minute)},
		{"fixture-released", "released", now.Add(time.Hour)},
	} {
		path := filepath.Join("write-windows", fmt.Sprintf("%x.json", sha256.Sum256([]byte(fixture.project))))
		put(path, map[string]any{
			"schema_version": 4, "project": fixture.project, "state": fixture.state, "reason": private,
			"holder_session": holder, "held_at": now.Add(-time.Hour), "updated_at": now.Add(-time.Hour),
			"expires_at": fixture.expiry, "hold_token_sha256": tokenHash,
			"mission_ref": fixture.project + "@m-12345678",
		})
	}

	type status struct {
		ObservedChats *int `json:"observed_chat_lanes"`
		Holds         []struct {
			Project      string `json:"project"`
			MissionRef   string `json:"mission_ref"`
			HolderStatus string `json:"holder_status"`
		} `json:"write_windows"`
		Sources []struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
		} `json:"sources"`
	}
	read := func() (status, map[string]bool) {
		t.Helper()
		before := announceLanesBinaryTree(t, state)
		out, stderr, code := c.runEnv(env, "admiral", "status", "--json")
		if code != 0 {
			t.Fatalf("admiral status exit %d: %s", code, stderr)
		}
		var view struct {
			Admiral status `json:"admiral"`
		}
		if err := json.Unmarshal([]byte(out), &view); err != nil {
			t.Fatalf("decode admiral status: %v", err)
		}
		if strings.Contains(out, private) || strings.Contains(out, tokenHash) {
			t.Fatal("admiral status exported private fixture data")
		}
		if !reflect.DeepEqual(before, announceLanesBinaryTree(t, state)) {
			t.Fatal("admiral status changed coordination state")
		}
		sources := make(map[string]bool, len(view.Admiral.Sources))
		for _, source := range view.Admiral.Sources {
			sources[source.Name] = source.OK
		}
		return view.Admiral, sources
	}
	view, sources := read()
	if !sources["write_windows"] || !sources["chat_lanes"] {
		t.Fatalf("missing successful hold and lane sources: %v", sources)
	}
	if view.ObservedChats == nil || *view.ObservedChats != 1 ||
		len(view.Holds) != 1 || view.Holds[0].Project != project ||
		view.Holds[0].MissionRef != mission || view.Holds[0].HolderStatus != "live" {
		t.Fatalf("non-squadron holder is missing or an inactive control was included: %+v", view)
	}

	writeLane("wrong process birth")
	view, _ = read()
	if len(view.Holds) != 1 || view.Holds[0].HolderStatus != "unknown" {
		t.Fatalf("reused PID proved a holder: %+v", view.Holds)
	}

	if err := os.Remove(filepath.Join(state, "chat_processes.json")); err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(state, "write-windows", strings.Repeat("c", 64)+".json"), "{bad")
	view, sources = read()
	if holdOK, holdPresent := sources["write_windows"]; !holdPresent || holdOK {
		t.Fatalf("corrupt hold was not reported as a partial source: %v", sources)
	}
	if laneOK, lanePresent := sources["chat_lanes"]; !lanePresent || laneOK {
		t.Fatalf("missing ledger was not reported as unavailable: %v", sources)
	}
	if len(view.Holds) != 1 || view.Holds[0].Project != project || view.Holds[0].HolderStatus != "unknown" {
		t.Fatalf("bad sources hid the valid hold: %+v", view.Holds)
	}
}
