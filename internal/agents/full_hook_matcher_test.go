package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

// Fable pass 67.75, finding 3: in gated Full the hook matcher was "Bash", so
// an owner Ask rule on WebFetch never reached the gate (the wall leaves Ask
// entries off when a gate is present) and a Write or Edit to policy.toml
// skipped the posture tripwire that is documented as never silent.
func TestFullHookMatcherRoutesWebFetchAndWrites(t *testing.T) {
	g := &permGate{sock: "/s", fullOrdinaryAuto: true, tier: AutonomyFull}
	var cfg struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
			} `json:"PreToolUse"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(g.settingsJSON("/p", false)), &cfg); err != nil || len(cfg.Hooks.PreToolUse) != 1 {
		t.Fatalf("bad settings JSON: %v", err)
	}
	m := "|" + cfg.Hooks.PreToolUse[0].Matcher + "|"
	for _, tool := range []string{"Bash", "WebFetch", "Edit", "Write", "MultiEdit", "NotebookEdit"} {
		if !strings.Contains(m, "|"+tool+"|") {
			t.Errorf("FULL_MATCHER_MISSING %s: %s", tool, m)
		}
	}
}

// The gate side: with the call routed, a WebFetch Ask rule cards under Full.
func TestFullWebFetchAskRuleCards(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "[policy]\nask = ['WebFetch']\n")
	d := f.ask(t, "WebFetch", map[string]string{"url": "https://example.com", "prompt": "x"})
	if !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("FULL_WEBFETCH_ASK_NOT_CARDED: %+v", d)
	}
}

// Control: routing writes through the gate must not card an ordinary edit.
func TestFullOrdinaryWriteStillAutoAllows(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	d := f.ask(t, "Write", map[string]string{"file_path": f.root + "/main.go", "content": "package main\n"})
	if d.Decision != "allow" || strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("FULL_ORDINARY_WRITE_CARDED: %+v", d)
	}
}
