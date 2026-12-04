package agentsignin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agentspec"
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

// Built-in chat providers and ACP presets can be offered without appearing in
// the interactive-dispatch registry. Read those catalogs directly so new
// entries are covered without adding another hand-maintained roster.
func TestChatProvidersAndACPPresetsHaveExplicitClaims(t *testing.T) {
	var names []string
	for _, spec := range agentspec.Registry() {
		names = append(names, spec.Name)
	}
	for _, preset := range agentspec.ACPPresets() {
		names = append(names, preset.Name)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			c, ok := For(name)
			if !ok {
				t.Fatalf("agentsignin has no claim for %q", name)
			}
			assertClaimWellFormed(t, c)
		})
	}
}

func TestAntigravityClaimNamesAccountCheckProbe(t *testing.T) {
	claim, _ := For("antigravity")
	for _, want := range []string{"--check-account", "agy models", "signed_in"} {
		if !strings.Contains(claim.AccountCheckDetail, want) {
			t.Errorf("Antigravity account check claim omits %q: %s", want, claim.AccountCheckDetail)
		}
	}
	if claim.AccountCheck != Degraded {
		t.Errorf("Antigravity account check claim = %q, want a limited model-list probe", claim.AccountCheck)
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

func TestOpenCodeClaimPinsQualifiedVersionAndCopilotPolicy(t *testing.T) {
	c, ok := For("opencode")
	if !ok || !strings.Contains(c.SignInDetail, "v2.4.4") || !strings.Contains(c.SignInDetail, "Copilot only") {
		t.Fatalf("opencode claim must pin v2.4.4 and the Copilot-only policy: %+v", c)
	}
	if !strings.Contains(c.AccountCheckDetail, "sign-in not verified") {
		t.Fatalf("account check must stay honest: %+v", c)
	}
}
