package projectdashboard

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/registry"
	"testing"
)

func TestOverviewMissionCountsCoverAllStatusesBeforeRowBudget(t *testing.T) {
	in := fixtureInputs()
	for _, status := range []string{"done", "done", "now", "next", "later", "now", "now", "now"} {
		in.Missions = append(in.Missions, registry.Mission{Status: status})
	}
	d := Build(in)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Counts *struct {
			Status                 string `json:"status"`
			Done, Now, Next, Later int
		} `json:"mission_counts"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Counts == nil {
		t.Fatal("Overview has no own Mission counts and must wait for Plan")
	}
	c := wire.Counts
	if c.Status != "available" || c.Done != 2 || c.Now != 4 || c.Next != 1 || c.Later != 1 {
		t.Fatalf("counts=%+v", c)
	}
	if len(d.Missions.Rows) != 4 || !d.Missions.HasMore {
		t.Fatalf("row budget changed: %+v", d.Missions)
	}
}
