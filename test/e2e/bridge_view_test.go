package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBridgeFleetDashboard(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	c.gitRepo("bravo")
	writeF(t, filepath.Join(repo, "commandem.toml"), `name = "alpha"
[[campaign]]
id = "c-12345678"
title = "Ship"
status = "now"
[[mission]]
id = "m-12345678"
title = "Build"
status = "now"
campaign = "Ship"
[[mission.task]]
title = "first"
done = true
[[mission.task]]
title = "second"
[[mission.comment]]
at = "2026-01-01T12:00:00Z"
text = "fixture update"
`)
	boardPath := supportPath(c.home, "squadrons", "sq-12345678.json")
	if err := os.MkdirAll(filepath.Dir(boardPath), 0700); err != nil {
		t.Fatal(err)
	}
	beat := time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)
	board := `{"schema_version":3,"id":"sq-12345678","title":"Fixture squadron","project":"alpha","mission_ref":"alpha@m-12345678","members":[{"id":"fixture-lane","agent":"claude","model":"fixture-model","status":"waiting_owner","task":"review result","heartbeat_at":"` + beat + `"}]}`
	writeF(t, boardPath, board)
	corruptPath := supportPath(c.home, "squadrons", "sq-87654321.json")
	writeF(t, corruptPath, "{")
	out, errout, code := c.run("projects", "dashboard", "--fleet", "--json")
	if code != 0 {
		t.Fatalf("fleet dashboard: %d %s", code, errout)
	}
	var response struct {
		Schema int `json:"schema_version"`
		View   struct {
			Lanes     []struct{ ID, Status, Model string }
			Squadrons []struct{ ID string }
			Waiting   int `json:"waiting_on_you"`

			Missions []struct {
				Project, ID string
				Done, Total int
				Owner       string `json:"owning_lane"`
			}
			Campaigns []struct {
				Project, ID string
				Done, Total int
			}
			Updates []struct{ Kind, Ref string }
		} `json:"bridge_view"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	v := response.View
	if response.Schema != 1 || len(v.Missions) != 1 || v.Missions[0].Project != "alpha" || v.Missions[0].Done != 1 || v.Missions[0].Total != 2 ||
		len(v.Campaigns) != 1 || v.Campaigns[0].Total != 1 || len(v.Updates) != 2 || v.Updates[0].Kind != "lane_beat" || v.Updates[1].Kind != "mission_comment" ||
		len(v.Squadrons) != 1 || len(v.Lanes) != 1 || v.Waiting != 1 || v.Lanes[0].Model != "fixture-model" || v.Missions[0].Owner != v.Lanes[0].ID {
		t.Fatalf("unexpected fleet payload: %s", out)
	}
	for path, want := range map[string]string{boardPath: board, corruptPath: "{"} {
		if after, err := os.ReadFile(path); err != nil || string(after) != want {
			t.Fatalf("fleet changed the stored squadron fixture: %v", err)
		}
	}
}
