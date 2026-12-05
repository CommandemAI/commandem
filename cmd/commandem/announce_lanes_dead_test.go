package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

// A ledger row whose process is gone is not a live lane: 2026-12-05 lane
// addresses went stale after relaunches and still read as accepted.
func TestAnnounceLanesDropsDeadPidAndKeepsLiveOne(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	t.Setenv("PATH", "/bin:/usr/bin")
	announceLaneAlive = realAnnounceLaneAlive

	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	deadPID := dead.Process.Pid
	live := os.Getpid()
	liveStart := agents.ProcLstart(live)
	if liveStart == "" {
		t.Skip("ps cannot report a start time here")
	}
	f.seed(t, fmt.Sprintf(`[
 {"pid":%d,"lstart":"Mon Oct 12 10:00:00 2026","project":"dead-one","agent":"claude","preferenceKey":"dead-one"},
 {"pid":%d,"lstart":%q,"project":"live-one","agent":"claude","preferenceKey":"live-one"},
 {"pid":%d,"lstart":"Mon Oct 12 10:00:00 2026","project":"recycled-pid","agent":"claude","preferenceKey":"recycled-pid"}
]`, deadPID, live, liveStart, live))

	r := chatLanesRun(t, true, "announce", "--lanes", "--json")
	if r.code != 0 {
		t.Fatalf("exit=%d stderr=%s", r.code, r.stderr)
	}
	var out struct {
		Lanes []struct {
			Project string `json:"project"`
			Live    *bool  `json:"live"`
		} `json:"lanes"`
		Dead int `json:"dead_lanes"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range out.Lanes {
		v := "unknown"
		if l.Live != nil {
			v = fmt.Sprint(*l.Live)
		}
		got[l.Project] = v
	}
	want := map[string]string{"dead-one": "false", "live-one": "true", "recycled-pid": "false"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("lanes = %v, want %v (rows kept, dead and recycled marked not live)", got, want)
	}
	if out.Dead != 2 {
		t.Errorf("dead_lanes = %d, want 2", out.Dead)
	}
}
