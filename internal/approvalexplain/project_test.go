// No owner evidence or authority is accessed.
package approvalexplain

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

func TestProjectSameStageOutcomeAndSourceConflictsAreOrderIndependent(t *testing.T) {
	base := fixtureEvent("conflict", "allow", "desktop_chat")
	for _, mutate := range []func(*interactionevents.Event){
		func(e *interactionevents.Event) { e.Outcome = "deny" },
		func(e *interactionevents.Event) { e.Source = "cli" },
	} {
		other := base
		mutate(&other)
		first := Project("conflict", []ReadResult{fixtureResult(base, other)})
		reverse := Project("conflict", []ReadResult{fixtureResult(other, base)})
		if first.State != "inconsistent" || !reflect.DeepEqual(first, reverse) {
			t.Fatal("same-key conflict was lost or selected by order")
		}
		if first.Provider != "unknown" || first.Source != "unknown" {
			t.Fatal("contradiction invented an owner")
		}
	}
}

func TestProjectContextConflictsCannotBeMergedAcrossExactID(t *testing.T) {
	mutations := map[string]func(*interactionevents.Event){
		"provider":     func(e *interactionevents.Event) { e.Provider = "codex" },
		"action":       func(e *interactionevents.Event) { e.ActionClass = "network" },
		"project":      func(e *interactionevents.Event) { e.ProjectID = "project-b" },
		"account":      func(e *interactionevents.Event) { e.AccountID = "account-b" },
		"account-kind": func(e *interactionevents.Event) { e.AccountIDKind = "kind-b" },
		"session":      func(e *interactionevents.Event) { e.SessionID = "session-b" },
		"run":          func(e *interactionevents.Event) { e.RunID = "run-b" },
		"turn":         func(e *interactionevents.Event) { e.TurnID = "turn-b" },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			base := fixtureEvent("context", "allow", "desktop_chat")
			base.ProjectID, base.AccountID, base.AccountIDKind = "project-a", "account-a", "kind-a"
			base.SessionID, base.RunID, base.TurnID = "session-a", "run-a", "turn-a"
			other := base
			other.ID = "other-event-same-approval"
			mutate(&other)
			out := Project("context", []ReadResult{fixtureResult(base, other)})
			if out.State != "inconsistent" {
				t.Fatal("authority context drift was arbitrarily joined")
			}
		})
	}
}

func TestProjectExactIDsDuplicatesAndMissingContextHaveDistinctOutcomes(t *testing.T) {
	allow := fixtureEvent("synthetic:id", "allow", "desktop_chat")
	deny := fixtureEvent("synthetic/id", "deny", "desktop_chat")
	unknown := fixtureEvent("Synthetic:id", "unknown", "provider")
	input := []ReadResult{fixtureResult(allow, allow, deny, unknown)}
	for id, want := range map[string]string{"synthetic:id": "resolved_allow", "synthetic/id": "resolved_deny", "Synthetic:id": "recorded_unknown_terminal", "synthetic": "unobserved"} {
		if got := Project(id, input); got.State != want {
			t.Fatal("exact-ID discrimination failed")
		}
	}
	out := Project("synthetic:id", input)
	if out.DuplicateRows != 1 || out.MatchedRows != 2 {
		t.Fatal("identical duplicate was discarded before projection or became conflict")
	}
	missing := allow
	missing.Provider = ""
	missing.Source = ""
	out = Project("synthetic:id", []ReadResult{fixtureResult(allow, missing)})
	if out.State != "resolved_allow" || out.Provider != "unknown" || out.Source != "unknown" {
		t.Fatal("missing context must reduce certainty without inventing a contradiction")
	}
}

func TestProjectDiscriminatesExpiryAllowanceDenialUnknownAndNoTerminal(t *testing.T) {
	for _, tc := range []struct{ stage, outcome, source, state string }{
		{"expired", "timeout", "timeout", "expired_timeout_deny"},
		{"expired", "allow", "timeout", "expired_allow"},
		{"resolved", "deny", "desktop_chat", "resolved_deny"},
		{"resolved", "unknown", "provider", "recorded_unknown_terminal"},
		{"requested", "", "provider", "recorded_no_terminal"},
		{"grant_reused", "allow", "policy", "grant_reused"},
	} {
		event := fixtureEvent("query", tc.outcome, tc.source)
		event.Stage = tc.stage
		out := Project("query", []ReadResult{fixtureResult(event)})
		if out.State != tc.state {
			t.Fatal("distinct recorded terminal became wrong category")
		}
		if tc.state == "expired_allow" && strings.Contains(out.Summary, "denied") {
			t.Fatal("expiry allowance was mislabeled denial")
		}
	}
}

func TestProjectSafeProjectionNeverSerializesPayloadContextOrUnknownTokens(t *testing.T) {
	canaries := []string{"QUERY_CANARY", "PROJECT_CANARY", "ACCOUNT_CANARY", "SESSION_CANARY", "REASON_CANARY", "PROVIDER_CANARY", "SOURCE_CANARY", "COVERAGE_CANARY"}
	event := fixtureEvent(canaries[0], "unknown", canaries[6])
	event.ProjectID, event.AccountID, event.SessionID = canaries[1], canaries[2], canaries[3]
	event.Reason, event.Provider = canaries[4], canaries[5]
	input := fixtureResult(event)
	input.Coverage.Reason = canaries[7]
	out := Project(canaries[0], []ReadResult{input})
	if out.State != "recorded_unknown_terminal" || out.Source != "unknown" || out.Provider != "unknown" || strings.Contains(out.Summary, "provider resolution") {
		t.Fatal("unknown metadata acquired provider ownership")
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		t.Fatal("projection serialization failed")
	}
	for _, canary := range canaries {
		if strings.Contains(string(encoded), canary) {
			t.Fatal("raw payload/context token leaked from safe projection")
		}
	}
	for _, field := range []string{"approval_id", "event_id", "project_id", "account_id", "session_id", "nonce", "socket", "preview", "tool", "url"} {
		if strings.Contains(string(encoded), "\""+field+"\"") {
			t.Fatal("unsafe event/registry field reached projection")
		}
	}
}

func TestProjectNetworkEvidenceCannotProveBrowserOwnership(t *testing.T) {
	event := fixtureEvent("network", "allow", "desktop_chat")
	event.ActionClass = "network"
	out := Project("network", []ReadResult{fixtureResult(event)})
	if out.ActionClass != "network" || out.Limits[0] != "Tool identity and browser ownership remain unknown." {
		t.Fatal("network category invented browser tool identity")
	}
}
