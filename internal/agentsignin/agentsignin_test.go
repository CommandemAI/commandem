package agentsignin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcli"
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

// Mission 1138: a claim detail is a standing statement, so it must never carry
// an installed-or-not note that a PATH change would falsify.
func TestNoClaimWritesDownAnInstallState(t *testing.T) {
	for _, name := range KnownAgents() {
		c, _ := For(name)
		for _, d := range []string{c.SignInDetail, c.AccountCheckDetail} {
			if strings.Contains(strings.ToLower(d), "not installed") {
				t.Errorf("%s claim states an install state that goes stale: %q", name, d)
			}
		}
	}
}

func TestACPPresetAgentsHaveSignInAndHonestAccountCheck(t *testing.T) {
	for name, want := range map[string]string{"copilot": "copilot login", "opencode": "opencode auth login", "cursor": "cursor-agent login"} {
		c, ok := For(name)
		if !ok || c.SignIn != Supported || !strings.Contains(c.SignInDetail, want) {
			t.Errorf("%s sign-in claim = %+v, want Supported naming %q", name, c, want)
		}
		if c.AccountCheck == Supported || !strings.Contains(c.AccountCheckDetail, "sign-in not verified") {
			t.Errorf("%s must not claim a verified account check without one: %+v", name, c)
		}
	}
	if g, _ := For("goose"); g.SignIn == Unavailable || !strings.Contains(g.SignInDetail, "goose configure") {
		t.Errorf("goose must offer its configure wizard: %+v", g)
	}
}

// Installed is read from PATH at call time, so it must flip with the PATH.
func TestInstalledReadsPATHNotNotes(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "cursor-agent")
	t.Setenv("PATH", dir)
	if _, installed, ok := Installed("cursor"); !ok || installed {
		t.Fatalf("empty PATH: installed=%v ok=%v", installed, ok)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, installed, ok := Installed("cursor"); !ok || !installed || p != bin {
		t.Fatalf("with the binary on PATH: %q installed=%v ok=%v", p, installed, ok)
	}
	if _, _, ok := Installed("claude"); ok {
		t.Fatal("an agent with no known PATH binary must report ok=false, not a guess")
	}
}
