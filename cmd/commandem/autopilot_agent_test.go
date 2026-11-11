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

// TestResolveAutopilotAgentRefusesGrok pins the EXPERIMENTAL Grok Build
// adapter's deliberate exclusion from autopilot (Mission m-0dbd288f):
// unlike codex/gemini/antigravity/goose/local, grokACPAdmission refuses
// EVERY unattended caller unconditionally, so autopilot must refuse before
// even confirming (which would otherwise show the misleading "AUTO-
// APPROVING every tool" text for a run guaranteed to fail its first turn).
func TestResolveAutopilotAgentRefusesGrok(t *testing.T) {
	a, err := resolveAutopilotAgent("Grok")
	if a != nil {
		t.Errorf("--agent grok must never return a usable TurnAgent for autopilot, got %v", a)
	}
	if err == nil {
		t.Fatal("--agent grok must be refused for autopilot")
	}
	if !strings.Contains(err.Error(), "chat") || !strings.Contains(err.Error(), "--approve") {
		t.Errorf("refusal should direct the user to `chat --agent grok --approve`: %v", err)
	}
}

func TestA2ADeliveryFollowsMeasuredRoutesOnly(t *testing.T) {
	for _, agent := range []string{"", "claude", " Claude "} {
		if !a2aDeliveryAllowed(agent, "any-model", "any-effort") {
			t.Errorf("%q: Claude path has passed the real-bus battery", agent)
		}
	}
	if !a2aDeliveryAllowed(" Codex ", " GPT-6-SOL ", " LOW ") {
		t.Error("measured Codex gpt-6-sol/low route stayed closed after its passing battery")
	}
	for _, route := range [][3]string{
		{"codex", "gpt-6-sol", ""},
		{"codex", "gpt-6-sol", "medium"},
		{"codex", "gpt-6-astra", "low"},
		{"gemini", "gpt-6-sol", "low"},
		{"antigravity", "gpt-6-sol", "low"},
		{"goose", "gpt-6-sol", "low"},
		{"local", "gpt-6-sol", "low"},
	} {
		if a2aDeliveryAllowed(route[0], route[1], route[2]) {
			t.Errorf("%q/%q/%q: delivery opened without matching evidence", route[0], route[1], route[2])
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

// Unattended local turns send the model no tools (watched-only executor), so
// an autopilot run could never edit anything. It must refuse before spending
// turns, and point at the watched path.
func TestAutopilotRefusesToollessLocalAgent(t *testing.T) {
	for _, n := range []string{"local", " Local "} {
		err := refuseToollessUnattended(n)
		if err == nil {
			t.Fatalf("%q: want refusal", n)
		}
		if !strings.Contains(err.Error(), "chat") || !strings.Contains(err.Error(), "--approve") {
			t.Errorf("refusal should name the watched path: %v", err)
		}
	}
	for _, n := range []string{"", "claude", "codex", "gemini", "goose"} {
		if err := refuseToollessUnattended(n); err != nil {
			t.Errorf("%q: unexpected refusal %v", n, err)
		}
	}
}

func TestGooseSandboxNoticeIsNotPinnedToAStaleVersion(t *testing.T) {
	n := gooseSandboxNotice(7)
	if strings.Contains(n, "1.51") {
		t.Fatalf("notice still pins goose 1.51: %s", n)
	}
	for _, want := range []string{"NO native sandbox", "verifier gate", "--max-turns=7"} {
		if !strings.Contains(n, want) {
			t.Errorf("notice missing %q: %s", want, n)
		}
	}
}
