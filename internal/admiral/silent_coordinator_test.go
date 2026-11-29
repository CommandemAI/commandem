package admiral

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// Lookout wake 32 (2026-11-29, sq-e1b1de3b): every in-process member carried
// the coordinator's own session, so the coordinator's own verified lane made
// each member a "live peer" and T7 called a quiet coordinator silent. The
// fixture keeps only the squadron's shape (ids, statuses, beats, sessions).
func TestT7WakeThirtyTwoSharedSessionIsNotAPeer(t *testing.T) {
	raw, err := os.ReadFile("testdata/wake32-squadron.json")
	if err != nil {
		t.Fatal(err)
	}
	var s squadron.Squadron
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 29, 18, 4, 46, 0, time.UTC)
	session, birth, pid := "coord-session", "coord-start", int64(301)
	turn := at.Add(-40 * time.Minute).Format(time.RFC3339)
	lanes := []chatlanes.Entry{{SessionID: &session, PID: &pid, Lstart: &birth, State: chatlanes.StateIdle, LastTurnEnd: &turn}}
	q := FromView(squadron.Derive(&s, at, squadron.Deps{}), lanes, func(p int, b string) bool { return p == 301 && b == birth })
	q.CoordinatorSilentSeconds = 29 * 60
	var got []rules.AdmiralEscalation
	for _, e := range rules.EvaluateAdmiral(rules.AdmiralSnapshot{Now: at, Squadrons: []rules.AdmSquadron{q}}) {
		if e.Trigger == "T7" {
			got = append(got, e)
		}
	}
	if len(got) != 0 {
		t.Fatalf("members sharing the coordinator's session are not peers; T7 fired: %+v", got)
	}
}
