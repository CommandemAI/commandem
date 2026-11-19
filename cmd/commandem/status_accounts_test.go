package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

func TestAccountsNeedYouBannerLineEmpty(t *testing.T) {
	if got := accountsNeedYouBannerLine(nil); got != "" {
		t.Fatalf("empty confirmed list produced a banner: %q", got)
	}
	if got := accountsNeedYouBannerLine([]accountsNeedYouItem{}); got != "" {
		t.Fatalf("empty confirmed list produced a banner: %q", got)
	}
}

// TestAccountsNeedYouBannerLineNamesAccountsAndFix is goal (1): the banner
// names the count, each account, and the exact fix command.
func TestAccountsNeedYouBannerLineNamesAccountsAndFix(t *testing.T) {
	items := []accountsNeedYouItem{
		{Agent: "codex", Profile: "work", Fix: "run `commandem model --agent codex --account work --sign-in`, then retry"},
		{Agent: "gemini", Profile: "default", Fix: "run `commandem model --agent gemini --account default --sign-in`, then retry"},
	}
	got := accountsNeedYouBannerLine(items)
	if !strings.Contains(got, "2 account") {
		t.Fatalf("banner missing count: %q", got)
	}
	for _, want := range []string{"codex/work", "gemini/default",
		"commandem model --agent codex --account work --sign-in",
		"commandem model --agent gemini --account default --sign-in"} {
		if !strings.Contains(got, want) {
			t.Fatalf("banner = %q, missing %q", got, want)
		}
	}
}

// TestAccountsNeedYouItemsFromIsProfileAware is goal (2): the fix text names
// `--account <profile>` for a named profile, reusing the SAME remedy a live
// agent run already shows (agents.AuthFailureNotice.Remedy), not a second,
// divergent wording.
func TestAccountsNeedYouItemsFromIsProfileAware(t *testing.T) {
	confirmed := []setupstate.ConfirmedAuthFailure{{Agent: "codex", Profile: "work"}}
	items := accountsNeedYouItemsFrom(confirmed)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	got := items[0]
	if got.Agent != "codex" || got.Profile != "work" {
		t.Fatalf("item identity lost: %+v", got)
	}
	if !strings.Contains(got.Fix, "--account work") || !strings.Contains(got.Fix, "--sign-in") {
		t.Fatalf("fix not profile-aware: %q", got.Fix)
	}
}

// TestAccountsNeedYouItemsFromCoversCodexAndGemini is goal (3).
func TestAccountsNeedYouItemsFromCoversCodexAndGemini(t *testing.T) {
	confirmed := []setupstate.ConfirmedAuthFailure{
		{Agent: "codex", Profile: "work"},
		{Agent: "gemini", Profile: "default"},
		{Agent: "claude", Profile: "team"},
	}
	items := accountsNeedYouItemsFrom(confirmed)
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.Agent] = true
		if it.Fix == "" {
			t.Fatalf("agent %s got no fix text", it.Agent)
		}
	}
	for _, agent := range []string{"claude", "codex", "gemini"} {
		if !seen[agent] {
			t.Fatalf("agent %s not covered: %+v", agent, items)
		}
	}
}

// TestAccountsNeedYouItemsFromClaudeNodeRemedy proves the node-aware claude
// remedy (SignInFix's existing COMMANDEM_NODE_RUNNER branch) still applies
// through the banner path -- one remedy convention, not a second one that
// forgets the node case.
func TestAccountsNeedYouItemsFromClaudeNodeRemedy(t *testing.T) {
	t.Setenv("COMMANDEM_NODE_RUNNER", "1")
	items := accountsNeedYouItemsFrom([]setupstate.ConfirmedAuthFailure{{Agent: "claude", Profile: "work"}})
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	if !strings.Contains(items[0].Fix, "claude setup-token") {
		t.Fatalf("claude-on-a-node fix = %q, want the node remedy", items[0].Fix)
	}
	if strings.Contains(items[0].Fix, "--sign-in") {
		t.Fatalf("claude-on-a-node fix still named the Mac-only flow: %q", items[0].Fix)
	}
}
