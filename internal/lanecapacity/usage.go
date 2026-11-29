package lanecapacity

import (
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/usagefleet"
	"time"
)

// Use only the account usage caches. Fold preserves missing windows and
// timestamps so the capacity verdict can distinguish stale quota evidence.
func UsageRows(now time.Time, claudeUsage func(string) *usagefleet.ClaudeUsage) []usagefleet.Row {
	var claude []usagefleet.ClaudeAccount
	for _, p := range usagefleet.Profiles("claude") {
		claude = append(claude, usagefleet.ClaudeAccount{Name: p.Name, Usage: claudeUsage(p.Name), Shape: agents.LoadWindowShape(p.Name, now), Written: usagefleet.ModTime(agents.ClaudeRealUsagePath(p.Name))})
	}
	profiles, err := agentaccount.StorageProfiles("codex")
	var codex []usagefleet.CodexAccount
	if err == nil {
		codex = usagefleet.LoadCodexSnapshot(profiles)
	}
	rows := usagefleet.Fold(usagefleet.Inputs{Now: now, ClaudeAccounts: claude, CodexAccounts: codex})
	seen := map[string]bool{}
	for _, row := range rows {
		if row.Window == "7d" {
			seen[row.Provider+"\x00"+row.Account] = true
		}
	}
	for _, provider := range []string{"claude", "codex", "gemini", "antigravity", "grok", "copilot"} {
		for _, profile := range usagefleet.Profiles(provider) {
			if !seen[provider+"\x00"+profile.Name] {
				rows = append(rows, usagefleet.Row{Provider: provider, Account: profile.Name, Kind: "subscription", Window: "7d", Evidence: "unreported"})
			}
		}
	}
	return rows
}
