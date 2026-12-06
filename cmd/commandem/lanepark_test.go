package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLaneParkRoundTripShowsOnLaneListing(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	raw, err := json.Marshal([]map[string]any{{
		"pid":           8101,
		"lstart":        "Thu Oct 15 10:00:00 2026",
		"project":       "fixture-park",
		"agent":         "claude",
		"state":         "idle",
		"address":       "claude@11111111-1111-4111-8111-111111111111",
		"session_id":    "park-session",
		"preferenceKey": "tab-park",
		"last_turn_end": "2026-10-15T12:00:00Z",
	}})
	if err != nil {
		t.Fatal(err)
	}
	f.seed(t, string(raw))
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	code, out := execVerb(t, "lane-park", "set", "claude@11111111-1111-4111-8111-111111111111", "--reason", "standing down")
	if code != 2 || !strings.Contains(out, "commandem: park until a time or a condition") {
		t.Fatalf("set without a term: %d %s", code, out)
	}
	code, out = execVerb(t, "lane-park", "set", "claude@11111111-1111-4111-8111-111111111111",
		"--until", until, "--reason", "standing down", "--by", "admiral", "--json")
	if code != 0 || !strings.Contains(out, `"active": true`) || !strings.Contains(out, "standing down") {
		t.Fatalf("set: %d %s", code, out)
	}
	before := chatLanesTree(t, f.home)
	listed := chatLanesRun(t, false, "announce", "--lanes")
	chatLanesTreeUnchanged(t, f.home, before)
	if listed.code != 0 || !strings.Contains(listed.stdout, "parked until=") || !strings.Contains(listed.stdout, "standing down") {
		t.Fatalf("text listing: code=%d stdout=%s stderr=%s", listed.code, listed.stdout, listed.stderr)
	}
	js := chatLanesRun(t, false, "announce", "--lanes", "--json")
	if js.code != 0 || !strings.Contains(js.stdout, `"lane_parks"`) || !strings.Contains(js.stdout, `"active": true`) {
		t.Fatalf("json listing: code=%d stdout=%s stderr=%s", js.code, js.stdout, js.stderr)
	}
	code, out = execVerb(t, "lane-park", "clear", "claude@11111111-1111-4111-8111-111111111111", "--json")
	if code != 0 || !strings.Contains(out, `"cleared": true`) {
		t.Fatalf("clear: %d %s", code, out)
	}
	after := chatLanesRun(t, false, "announce", "--lanes")
	if strings.Contains(after.stdout, "parked until=") {
		t.Fatalf("cleared lane still listed as parked:\n%s", after.stdout)
	}
}
