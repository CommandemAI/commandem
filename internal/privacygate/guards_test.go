package privacygate

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/privacy"
)

var ownerPromptFinding = []privacy.Finding{{Category: "personal_data", Kind: "email_address", Path: "prompt", MatchDigest: "d"}}

// Guard 1 of 2: ResolveAuthorship. An unattended request or an agent process
// is never the owner, whatever it declares. Removing the `unattended ||
// AgentProcess()` branch turns this red (recorded in the commit that added it).
func TestGuardResolveAuthorshipForcesAgent(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	for _, claim := range []string{"owner_composed", "owner_relayed", "automatic", "relayed", "unknown", ""} {
		if got := ResolveAuthorship(claim, true); got != AuthorAgent {
			t.Errorf("unattended claim %q resolved to %s", claim, got)
		}
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(env, "1")
		if got := ResolveAuthorship("owner_composed", false); got != AuthorAgent {
			t.Errorf("%s: owner claim resolved to %s", env, got)
		}
		t.Setenv(env, "")
	}
	if got := ResolveAuthorship("owner_composed", false); got != AuthorOwnerComposed {
		t.Fatalf("a watched owner claim must stand: %s", got)
	}
}

// Guard 2 of 2: ownerGoverned. Even handed an owner authorship, the owner rule
// does not apply to an unattended request or an agent process. Removing
// `!unattended` or `!agentProcess` from it turns this red.
func TestGuardOwnerRuleNeverGovernsUnattendedOrAgentProcess(t *testing.T) {
	for _, author := range []Authorship{AuthorOwnerComposed, AuthorOwnerRelayed} {
		if !ownerGoverned(author, false, false, ownerPromptFinding) {
			t.Fatalf("%s in a watched chat must take the owner rule", author)
		}
		if ownerGoverned(author, true, false, ownerPromptFinding) {
			t.Errorf("%s took the owner rule while unattended", author)
		}
		if ownerGoverned(author, false, true, ownerPromptFinding) {
			t.Errorf("%s took the owner rule inside an agent process", author)
		}
	}
	for _, author := range []Authorship{AuthorAutomatic, AuthorRelayed, AuthorAgent, AuthorUnknown} {
		if ownerGoverned(author, false, false, ownerPromptFinding) {
			t.Errorf("%s took the owner rule", author)
		}
	}
}

// Both guards together, through the real gate: with the owner rule at label
// and the non-owner rule at block, an unattended owner claim is refused. This
// stays green when either guard alone is removed; that is what two guards buy.
func TestUnattendedOwnerClaimIsRefusedWhenNonOwnerTextIsBlocked(t *testing.T) {
	dir := logOnlyEnv(t, "", "privacy_owner_messages = \"label\"\nprivacy_other_messages = \"block\"\n")
	for _, claim := range []string{"owner_composed", "owner_relayed"} {
		_, err := Check(Request{WorkingDir: dir, Provider: "local", Prompt: ownerEmailText, Authorship: claim, Unattended: true, Acknowledged: true})
		if r := refusal(err); r == nil || r.Ackable || r.Result.Decision.RuleID != RowOtherBlock {
			t.Fatalf("claim %s: %v %+v", claim, err, r)
		}
	}
}
