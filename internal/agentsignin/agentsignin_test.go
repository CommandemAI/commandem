package agentsignin

import (
	"testing"

	"github.com/Scarcrux/commandem/internal/agentcli"
)

func validLevel(l Level) bool {
	return l == Supported || l == Degraded || l == Unavailable
}

// TestEveryRegisteredAgentHasAnExplicitClaim is the completeness gate the
// owner asked for: "a new agent can't ship without an explicit claim." If a
// future agent is appended to agentcli's registry without a matching entry
// here, this test fails loudly instead of the new agent silently reading as
// unaudited.
func TestEveryRegisteredAgentHasAnExplicitClaim(t *testing.T) {
	for _, name := range agentcli.Names() {
		t.Run(name, func(t *testing.T) {
			c, ok := For(name)
			if !ok {
				t.Fatalf("agentcli registers %q but agentsignin has no claim for it", name)
			}
			assertClaimWellFormed(t, c)
		})
	}
}

// Two agents sit outside agentcli's interactive-dispatch registry
// (antigravity is chat-only; local is the OpenAI-compatible chat server) but
// are still part of the owner's named roster ("claude, codex, gemini,
// antigravity, grok, copilot, aider, goose, local, acp:*"), so they get
// their own explicit check.
func TestOutOfRegistryAgentsHaveAnExplicitClaim(t *testing.T) {
	for _, name := range []string{"antigravity", "local"} {
		t.Run(name, func(t *testing.T) {
			c, ok := For(name)
			if !ok {
				t.Fatalf("agentsignin has no claim for %q", name)
			}
			assertClaimWellFormed(t, c)
		})
	}
}

// An arbitrary declared custom ACP profile normalizes to one "acp" category
// claim -- commandem has no vendor-specific knowledge of a user's own binary.
func TestDeclaredACPProfilesResolveToTheACPCategoryClaim(t *testing.T) {
	for _, name := range []string{"acp:my-custom-cli", "acp:ANOTHER", "ACP:mixed-Case"} {
		t.Run(name, func(t *testing.T) {
			got, ok := For(name)
			if !ok {
				t.Fatalf("For(%q) resolved to no claim", name)
			}
			want, _ := For("acp")
			if got != want {
				t.Fatalf("For(%q) = %+v, want the shared acp category claim %+v", name, got, want)
			}
			if got.SignIn != Unavailable || got.AccountCheck != Unavailable {
				t.Fatalf("a declared custom CLI must never be claimed as commandem-verified: %+v", got)
			}
		})
	}
}

func TestUnknownAgentHasNoClaim(t *testing.T) {
	if _, ok := For("not-a-real-agent"); ok {
		t.Fatal("an unregistered agent name must not resolve to a claim")
	}
}

func TestForIsCaseAndWhitespaceInsensitive(t *testing.T) {
	want, ok := For("grok")
	if !ok {
		t.Fatal("INVALID fixture: grok must have a claim")
	}
	for _, variant := range []string{"GROK", " grok ", "Grok"} {
		got, ok := For(variant)
		if !ok || got != want {
			t.Fatalf("For(%q) = %+v, %v; want %+v, true", variant, got, ok, want)
		}
	}
}

// KnownAgents must never silently drift from the claims table (e.g. a typo'd
// key that both For and KnownAgents read from the same map would hide).
func TestKnownAgentsMatchesClaimsTable(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range KnownAgents() {
		if seen[name] {
			t.Fatalf("KnownAgents returned %q more than once", name)
		}
		seen[name] = true
		if _, ok := For(name); !ok {
			t.Fatalf("KnownAgents named %q but For could not resolve it", name)
		}
	}
	for _, want := range []string{"claude", "codex", "gemini", "antigravity", "grok", "copilot", "aider", "goose", "local", "acp"} {
		if !seen[want] {
			t.Fatalf("KnownAgents is missing the audited agent %q", want)
		}
	}
}

func assertClaimWellFormed(t *testing.T, c Claim) {
	t.Helper()
	if !validLevel(c.SignIn) || !validLevel(c.AccountCheck) {
		t.Fatalf("claim has an invalid level: %+v", c)
	}
	if c.SignInDetail == "" || c.AccountCheckDetail == "" {
		t.Fatalf("claim is missing a human-readable detail: %+v", c)
	}
}
