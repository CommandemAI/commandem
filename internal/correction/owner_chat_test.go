package correction

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestOwnerChatCaptureUsesTrustedBindingAndPrivateRecipientChecks(t *testing.T) {
	configs := append(cfgs(), registry.ProjectConfig{
		Name: "Commandem-sensitive", Tags: []string{"agent-worktree"},
		Privacy: privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential},
	})
	turn := OwnerChatTurn{
		Project: "Commandem-claude-5", Agent: "claude", Account: "default", SessionID: "fixture-session",
		Text: "  Prefer the frozen local fixture.  ", Mode: privacy.ModeStandard,
		Authenticated: true, OwnerComposed: true, Designated: true,
	}
	live := []LiveChatRecipient{
		{Project: "Commandem", Address: "codex:base-fixture", Mode: privacy.ModeStandard},
		{Project: "Commandem", Address: "codex:base-fixture", Mode: privacy.ModeStandard},
		{Project: "Commandem", Address: "codex:incognito-fixture", Mode: privacy.ModeIncognito},
		{Project: "Commandem", Address: "codex:unknown-fixture"},
		{Project: "Commandem-sensitive", Address: "codex:sensitive-fixture", Mode: privacy.ModeStandard},
		{Project: "Pathem", Address: "codex:unrelated-fixture", Mode: privacy.ModeStandard},
	}
	got, ok := PlanOwnerChatCapture(configs, turn, live)
	if !ok {
		t.Fatal("authenticated and designated standard owner turn was not captured")
	}
	entry := got.Entry
	if entry.Kind != memory.KindCorrection || entry.Project != "Commandem" || entry.BaseProject != "Commandem" ||
		entry.Scope != ScopeProject || entry.Agent != "claude" || entry.Account != "default" ||
		entry.SessionID != "fixture-session" || entry.Text != "Prefer the frozen local fixture." {
		t.Fatalf("capture lost trusted provenance or widened scope: %+v", entry)
	}
	if len(got.Recipients) != 1 || got.Recipients[0] != live[0] {
		t.Fatalf("expected only one eligible exact live binding, got %+v", got.Recipients)
	}

	for _, tc := range []struct {
		name  string
		alter func(*OwnerChatTurn)
	}{
		{"missing authentication", func(t *OwnerChatTurn) { t.Authenticated = false }},
		{"relayed text", func(t *OwnerChatTurn) { t.OwnerComposed = false }},
		{"no explicit designation", func(t *OwnerChatTurn) { t.Designated = false }},
		{"incognito", func(t *OwnerChatTurn) { t.Mode = privacy.ModeIncognito }},
		{"unknown mode", func(t *OwnerChatTurn) { t.Mode = "" }},
		{"unknown project", func(t *OwnerChatTurn) { t.Project = "Not registered" }},
		{"sensitive workbench", func(t *OwnerChatTurn) { t.Project = "Commandem-sensitive" }},
		{"missing session binding", func(t *OwnerChatTurn) { t.SessionID = "" }},
		{"empty correction", func(t *OwnerChatTurn) { t.Text = " " }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := turn
			tc.alter(&bad)
			if _, ok := PlanOwnerChatCapture(configs, bad, live); ok {
				t.Fatal("ineligible turn produced a correction")
			}
		})
	}
}
