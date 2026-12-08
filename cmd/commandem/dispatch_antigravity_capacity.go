package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/modelpool"
)

// antigravityQuotaReader returns an account's `agy usage` report, or nil when
// none can be read (lookup off, agy missing, read failed). It is a variable so
// tests supply fixtures instead of running agy.
var antigravityQuotaReader = func(home string, now time.Time) *agents.AntigravityQuotaReport {
	if !agents.AntigravityUsageLookupEnabled() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rep, err := agents.ReadAntigravityUsage(ctx, home, now)
	if err != nil || !rep.HasAnyWindow() {
		return nil
	}
	return rep
}

func antigravityRowHome(row roleRow) string {
	if row.accountHome != "" {
		return row.accountHome
	}
	home, _ := os.UserHomeDir()
	return home
}

// recordedAntigravityQuota says whether the row's account cannot take a turn
// for its model. Fresh `agy usage` buckets decide when they exist and are
// per model group: an account at 0% Gemini with 50% Claude and GPT left is not
// limited for a Claude or GPT turn. A turn with no known model group is limited
// only when every group is exhausted. Without a report, the recorded limit file
// decides, as before.
func recordedAntigravityQuota(row roleRow, limits map[string]agents.AntigravityLimit, now time.Time) error {
	families := []string{agents.AntigravityFamilyGemini, agents.AntigravityFamilyClaudeGPT}
	if f := agents.AntigravityModelFamily(row.Model); f != "" {
		families = []string{f}
	}
	// A report is decisive only when it has a window for a family this turn
	// draws from; otherwise it says nothing about the turn and the recorded
	// limit file decides.
	if rep := antigravityQuotaReader(antigravityRowHome(row), now); antigravityReportCovers(rep, families) {
		var window, reset string
		for _, f := range families {
			hit, w, r := rep.FamilyExhausted(f)
			if !hit {
				return nil
			}
			window, reset = w, r
		}
		return &agents.QuotaExhaustedError{Provider: "antigravity", Account: row.Account, Window: window, ResetAt: reset}
	}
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

// antigravityReportCovers says whether the report has at least one window in
// any of the given quota families.
func antigravityReportCovers(rep *agents.AntigravityQuotaReport, families []string) bool {
	if rep == nil {
		return false
	}
	for _, f := range families {
		b := rep.Gemini
		if f == agents.AntigravityFamilyClaudeGPT {
			b = rep.ClaudeGPT
		}
		if b.Weekly != nil || b.FiveHour != nil {
			return true
		}
	}
	return false
}

// Use the same recent profile-generation evidence as Antigravity model tier
// routing. A registry name or an unreported usage row cannot prove sign-in.
func eligibleAntigravityFallback(from roleRow, now time.Time) (roleRow, bool) {
	profiles, err := agentaccount.List("antigravity")
	if err != nil {
		return roleRow{}, false
	}
	limits := agents.AntigravityLimits()
	fromFingerprint := antigravityQuotaReader(antigravityRowHome(from), now).Fingerprint()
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
		// An account reporting the same buckets to the second as the one that
		// just ran out is very likely the same sign-in, so it is no way out.
		if fromFingerprint != "" && antigravityQuotaReader(antigravityRowHome(to), now).Fingerprint() == fromFingerprint {
			continue
		}
		if recordedAntigravityQuota(to, limits, now) == nil {
			return to, true
		}
	}
	return roleRow{}, false
}
