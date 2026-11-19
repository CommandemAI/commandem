package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/setupstate"
	"github.com/CommandemAI/commandem/internal/support"
)

// accountsNeedYouItem is `status`'s own wire shape: just enough to name the
// account and the exact fix. It is deliberately NOT setupstate.AgentItem --
// that type's Fix field is the `commandem account --agent X login Y`
// convention `setup`/`doctor`/`clis` already show (suggestedAgentSignIn).
// This banner instead reuses agents.AuthFailureNotice.Remedy(), the SAME
// profile-aware, node-aware text a live agent run already shows the owner
// when its sign-in dies -- so a dead account gets one consistent remedy
// fleet-wide, not a second wording depending on which surface noticed.
type accountsNeedYouItem struct {
	Agent   string `json:"agent"`
	Profile string `json:"profile"`
	Fix     string `json:"fix"`
}

// accountsNeedYouProfiles lists every registered claude/codex/gemini
// profile. Pure registry reads (agentaccount.List), no subprocess -- this
// runs on every `status`/`stream` tick and must stay that cheap.
func accountsNeedYouProfiles() []setupstate.AgentProfile {
	var profiles []setupstate.AgentProfile
	for _, agent := range []string{"claude", "codex", "gemini"} {
		found, err := agentaccount.List(agent)
		if err != nil {
			// Best-effort: a registry read failure never blocks status; it
			// just means this agent contributes no rows this call.
			continue
		}
		for _, profile := range found {
			profiles = append(profiles, setupstate.AgentProfile{
				Agent:            agent,
				Profile:          profile,
				InheritedDefault: profile.Name == agentaccount.DefaultName && profile.RuntimeHome(agent) != "",
			})
		}
	}
	return profiles
}

// accountsNeedYouItems is the read-only, probe-free signal behind `status`'s
// "N accounts need you" banner (and the additive --json field of the same
// name): it reuses setupstate's own confirmed-negative definition
// (needs_attention / last_real_use_auth_failed, sourced only from
// receipts.jsonl), never setupstate's native-probe path (claude auth status
// / codex login status) that `setup`/`doctor`/`clis` use -- so a status or
// stream poll every few seconds never spawns a subprocess per registered
// profile, and never triggers a sign-in or spends anything.
func accountsNeedYouItems() []accountsNeedYouItem {
	profiles := accountsNeedYouProfiles()
	if len(profiles) == 0 {
		return nil
	}
	receipts := setupstate.ReadReceiptEvidence(support.Path("receipts.jsonl"))
	return accountsNeedYouItemsFrom(setupstate.ConfirmedAuthFailures(profiles, receipts, time.Now().UTC()))
}

// accountsNeedYouItemsFrom maps setupstate's confirmed-negative identities
// into the profile-aware fix text, split out from accountsNeedYouItems so
// the mapping itself (goals 2/3: profile-aware, codex+gemini covered) is
// unit-testable without touching the real profile registry or receipts
// journal.
func accountsNeedYouItemsFrom(confirmed []setupstate.ConfirmedAuthFailure) []accountsNeedYouItem {
	items := make([]accountsNeedYouItem, 0, len(confirmed))
	for _, c := range confirmed {
		notice := agents.AuthFailureNotice{
			Agent: c.Agent, Profile: c.Profile,
			Source: "registry_home", Binding: "registry_home", Reason: "authentication_failed",
		}
		items = append(items, accountsNeedYouItem{Agent: c.Agent, Profile: c.Profile, Fix: notice.Remedy()})
	}
	return items
}

// accountsNeedYouBannerLine is the pure decision behind the one-line banner,
// unit-testable like fleetStaleBannerLine/workbenchIdleBannerLine: empty
// with no confirmed auth failures, else "N account(s) need you" naming each
// account and its exact fix command.
func accountsNeedYouBannerLine(items []accountsNeedYouItem) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		label := item.Agent + "/" + item.Profile
		if item.Fix != "" {
			label += " (" + item.Fix + ")"
		}
		parts = append(parts, label)
	}
	return fmt.Sprintf("%d account(s) need you: %s", len(items), strings.Join(parts, "; "))
}
