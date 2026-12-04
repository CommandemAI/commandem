package main

import (
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/modelpool"
)

func recordedAntigravityQuota(row roleRow, limits map[string]agents.AntigravityLimit, now time.Time) error {
	for name, limit := range limits {
		if !strings.EqualFold(name, row.Account) {
			continue
		}
		if reset, err := time.Parse(time.RFC3339, limit.ResetsAt); err == nil && reset.After(now) {
			return &agents.QuotaExhaustedError{Provider: "antigravity", Account: row.Account, Window: "unknown", ResetAt: limit.ResetsAt}
		}
	}
	return nil
}

// Use the same recent profile-generation evidence as Antigravity model tier
// routing. A registry name or an unreported usage row cannot prove sign-in.
func eligibleAntigravityFallback(from roleRow, now time.Time) (roleRow, bool) {
	profiles, err := agentaccount.List("antigravity")
	if err != nil {
		return roleRow{}, false
	}
	limits := agents.AntigravityLimits()
	for _, profile := range profiles {
		if strings.EqualFold(profile.Name, from.Account) ||
			(from.FallbackAccount != "" && !strings.EqualFold(profile.Name, from.FallbackAccount)) {
			continue
		}
		models := modelpool.ReadAntigravityTierCatalog(profile, now)
		if len(models) == 0 || (from.Model != "" && from.Model != "default" && !slices.Contains(models, from.Model)) {
			continue
		}
		to := from
		to.Account, to.accountHome = profile.Name, profile.RuntimeHome("antigravity")
		if recordedAntigravityQuota(to, limits, now) == nil {
			return to, true
		}
	}
	return roleRow{}, false
}
