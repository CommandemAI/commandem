package cliupdate

import (
	"strings"
	"testing"
)

// Every refusal in DecodeAgentsActivity names its own check. They all used to
// read "agents_store_invalid", so a parseable store (84 per-project States with
// no phase and no waiting flag in a real 705-record store, live test
// 2026-11-05) could not be told from a corrupt one. None may become confirmed.
func TestAgentsActivityRefusalsNameTheirCheck(t *testing.T) {
	for name, tc := range map[string]struct{ raw, reason string }{
		"invalid utf8":          {"{\"agents\":{},\"x\":\"\xff\"}", "agents_store_not_utf8"},
		"not an object":         {`[]`, "agents_store_not_object"},
		"no sections":           {`{"schema_version":2}`, "agents_store_no_sections"},
		"agents not object":     {`{"agents":[]}`, "agents_store_agents_section_invalid"},
		"runs null":             {`{"agents":{},"runs":null}`, "agents_store_runs_section_invalid"},
		"record not object":     {`{"agents":{"p":null}}`, "agents_store_record_not_object"},
		"wrong bool":            {`{"agents":{"p":{"phase":"done","waiting_input":"false"}}}`, "agents_store_record_field_type"},
		"null phase":            {`{"agents":{"p":{"agent":"codex","phase":null}}}`, "agents_store_record_null_field"},
		"unattributed wait":     {`{"agents":{"p":{"phase":"done","chat_waiting_input":true}}}`, "agents_store_waiting_unattributed"},
		"empty owner":           {`{"agents":{"p":{"phase":"done","chat_waiting_owners":{"":"codex"}}}}`, "agents_store_waiting_owner_empty"},
		"phase-less idle State": {`{"agents":{"p":{"agent":"codex","session":"s"}}}`, "agents_store_record_no_phase"},
		"future phase":          {activityFixture("future-phase", "codex"), "agents_store_phase_unknown"},
		"future schema":         {`{"schema_version":9,"agents":{}}`, "agents_store_schema_unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			got := DecodeAgentsActivity(strings.NewReader(tc.raw), "codex")
			if got.State != Unknown || got.Coverage.AgentsStore || got.Reason != tc.reason {
				t.Fatalf("got %+v, want Unknown/%s", got, tc.reason)
			}
			if got.Reason == "agents_store_invalid" {
				t.Fatal("generic reason returned")
			}
		})
	}
}
