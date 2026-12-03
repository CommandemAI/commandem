package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAnnounceMissionRefSurvivesLegacyReceipt(t *testing.T) {
	const project = "mission-notes"
	const lane = "codex@22222222-2222-4222-8222-222222222222"
	c := newCLI(t)
	state := filepath.Join(c.home, "announce-mission-support")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state}
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
		return out
	}
	run("add", c.gitRepo(project))
	run("roadmap", project, "--add", "Link notes to this Mission")
	var board struct {
		Missions []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(run("roadmap", project, "--json")), &board); err != nil || len(board.Missions) != 1 || board.Missions[0].ID == "" {
		t.Fatalf("fixture roadmap: %+v, %v", board, err)
	}
	ref := project + "@" + board.Missions[0].ID
	out := run("announce", "--to", lane, "--mission", ref, "--json", project, "Private note")
	var staged struct{ IDs []string }
	if err := json.Unmarshal([]byte(out), &staged); err != nil || len(staged.IDs) != 1 {
		t.Fatalf("stage result: %q, %v", out, err)
	}
	id := staged.IDs[0]
	inspect := func(lifecycle, wantRef string) time.Time {
		t.Helper()
		var result struct {
			Receipt struct {
				Lifecycle  string
				MissionRef string    `json:"mission_ref"`
				StagedAt   time.Time `json:"staged_at"`
			}
		}
		out := run("announce", "--receipt", id, "--json")
		if err := json.Unmarshal([]byte(out), &result); err != nil || result.Receipt.Lifecycle != lifecycle || result.Receipt.MissionRef != wantRef {
			t.Fatalf("want lifecycle %s and mission ref %q: %s (%v)", lifecycle, wantRef, out, err)
		}
		return result.Receipt.StagedAt
	}
	created := inspect("staged", ref)
	// Existing desktop releases write a typed receipt with no Mission field.
	writeReceipt := func(project string, stagedAt time.Time) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"schema_version": 1, "id": id, "project": project, "outcome": "delivered",
			"staged_at": stagedAt, "resolved_at": time.Now().UTC(), "to": lane,
			"draft_requested": false, "reason": "live_lane_accepted", "matching_lanes": 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		announceLanesBinaryWrite(t, filepath.Join(state, "announce_receipts", id+".json"), string(raw))
	}
	writeReceipt(project, created.Truncate(time.Millisecond))
	if err := os.Remove(filepath.Join(state, "announce", id+".json")); err != nil {
		t.Fatal(err)
	}
	inspect("delivered", ref)
	writeReceipt("unrelated-project", created)
	inspect("delivered", "")
	writeReceipt(project, created.Add(-time.Second))
	inspect("delivered", "")
	writeReceipt(project, created)
	raw, err := json.Marshal(map[string]any{
		"schema_version": 1, "id": id, "acted_at": time.Now().UTC(),
		"evidence": "fixture evidence", "from": lane,
	})
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(state, "announce_acks", id+".json"), string(raw))
	inspect("acted", ref)

	frozen := announceLanesBinaryTree(t, state)
	for _, refusal := range []struct {
		args []string
		want string
	}{
		{[]string{"--to", "@worker", project}, "exact live"},
		{[]string{"--to", "@worker", "--when", "codex-available", project}, "exact live"},
		{[]string{"--to", lane, "--all"}, "exact"},
		{[]string{"--to", lane, "mission-note"}, "exact"},
		{[]string{"--to", lane, project, "--mission", "unrelated-project@" + board.Missions[0].ID}, "target project"},
		{[]string{"--to", lane, project, "--mission", project + "@m-00000000"}, "current Mission"},
	} {
		args := append([]string{"announce", "--mission", ref}, refusal.args...)
		_, stderr, code := c.runEnv(env, append(args, "Must not stage")...)
		if code == 0 || !strings.Contains(stderr, refusal.want) {
			t.Fatalf("want refusal %q for %v: exit=%d stderr=%q", refusal.want, refusal.args, code, stderr)
		}
	}
	run("announce", "--dry-run", "--to", lane, "--mission", ref, project, "Preview")
	if !reflect.DeepEqual(frozen, announceLanesBinaryTree(t, state)) {
		t.Fatal("a refusal or preview changed the note stores")
	}
}
