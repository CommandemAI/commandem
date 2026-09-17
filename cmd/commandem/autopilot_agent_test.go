package main

import (
	"strings"
	"testing"
)

func TestResolveAutopilotAgent(t *testing.T) {
	for _, n := range []string{"", "claude", " Claude "} {
		if a, err := resolveAutopilotAgent(n); a != nil || err != nil {
			t.Errorf("%q: want claude path (nil,nil), got %v,%v", n, a, err)
		}
	}
	if a, err := resolveAutopilotAgent("codex"); err != nil || a == nil || a.Name() != "codex" {
		t.Errorf("codex: got %v,%v", a, err)
	}
	if _, err := resolveAutopilotAgent("cursor"); err == nil {
		t.Error("unknown agent must be refused, not silently mapped")
	}
}

func TestA2ADeliveryStaysClosedUntilEachProviderBatteryPasses(t *testing.T) {
	for _, agent := range []string{"", "claude", " Claude "} {
		if !a2aDeliveryAllowed(agent) {
			t.Errorf("%q: Claude path has passed the real-bus battery", agent)
		}
	}
	for _, agent := range []string{"codex", "gemini", "antigravity", "goose", "local"} {
		if a2aDeliveryAllowed(agent) {
			t.Errorf("%q: delivery opened before its separate phase-388 battery", agent)
		}
	}
}

func TestValidateAgentFlags(t *testing.T) {
	cases := []struct {
		name            string
		agent           string
		sandbox, web    bool
		allow, caps     []string
		verify          string
		force           bool
		wantErrContains string
	}{
		{"claude ignores all", "claude", true, true, []string{"gh"}, []string{"x"}, "", false, ""},
		{"codex with verify ok", "codex", false, false, nil, nil, "go test ./...", false, ""},
		{"codex without verify refused", "codex", false, false, nil, nil, "", false, "--verify is required"},
		{"codex without verify but forced", "codex", false, false, nil, nil, "", true, ""},
		{"codex sandbox inert", "codex", true, false, nil, nil, "t", false, "--sandbox"},
		{"codex allow-web inert", "codex", false, true, nil, nil, "t", false, "--allow-web"},
		{"codex allow inert", "codex", false, false, []string{"gh"}, nil, "t", false, "--allow"},
		{"codex cap inert", "codex", false, false, nil, []string{"ssh *"}, "t", false, "--cap"},
	}
	for _, c := range cases {
		err := validateAgentFlags(c.agent, c.sandbox, c.web, c.allow, c.caps, c.verify, c.force)
		if c.wantErrContains == "" && err != nil {
			t.Errorf("%s: unexpected %v", c.name, err)
		}
		if c.wantErrContains != "" && (err == nil || !strings.Contains(err.Error(), c.wantErrContains)) {
			t.Errorf("%s: want error containing %q, got %v", c.name, c.wantErrContains, err)
		}
	}
}
