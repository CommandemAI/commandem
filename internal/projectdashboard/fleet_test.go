package projectdashboard

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
)

func TestBridgePlanDeadlineParity(t *testing.T) {
	var fixture []struct {
		Due, Now, Completion, State string
		Finished                    bool
	}
	data, err := os.ReadFile("../../contract/plan-deadline-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil || len(fixture) == 0 {
		t.Fatalf("invalid cases: %v", err)
	}
	for _, f := range fixture {
		if got := planDeadlineState(f.Due, deadlineFacts{f.Finished, fleetTime(f.Completion)}, fleetTime(f.Now), time.UTC); got != f.State {
			t.Errorf("due %s at %s completed %t: %s, want %s", f.Due, f.Now, f.Finished, got, f.State)
		}
	}
}

func TestBridgeUpdatesCapAndStableTie(t *testing.T) {
	now := time.Now()
	var view FleetView
	for i := range fleetUpdateCap + 3 {
		view.addUpdate(FleetUpdate{now.Add(time.Duration(i%3) * time.Second), "lane_beat", "p", strconv.Itoa(i), "fixture"})
	}
	view.finish()
	if !view.UpdatesHasMore || len(view.Updates) != fleetUpdateCap {
		t.Fatal("missing cap or truncation evidence")
	}
	for i := 1; i < len(view.Updates); i++ {
		a, b := view.Updates[i-1], view.Updates[i]
		if a.At.Before(b.At) || (a.At.Equal(b.At) && a.Ref > b.Ref) {
			t.Fatalf("out of order: %v %v", a, b)
		}
	}
}

func TestBridgeChatRequiresExactOwnerAndProxyBirths(t *testing.T) {
	owner, proxy := int64(21), int64(22)
	l := chatlanes.Entry{PID: &proxy, OwnerPID: &owner, Lstart: text("proxy birth"), OwnerLstart: text("owner birth")}
	table := map[int]fleetProcess{21: {1, "owner birth"}, 22: {21, "proxy birth"}}
	if !fleetChatOwned(l, table) {
		t.Fatal("live fixture rejected")
	}
	table[22] = fleetProcess{1, "proxy birth"}
	if fleetChatOwned(l, table) {
		t.Fatal("unrelated proxy was verified")
	}
	table[22] = fleetProcess{21, "reused PID"}
	if fleetChatOwned(l, table) {
		t.Fatal("reused PID was verified")
	}
}
