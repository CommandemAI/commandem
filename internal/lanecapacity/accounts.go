package lanecapacity

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func accountSnapshots(rows []usagefleet.Row) []Account {
	out := []Account{}
	index := map[string]int{}
	for _, row := range rows {
		if row.Kind != "subscription" || (row.Window != "7d" && row.Window != "5h") {
			continue
		}
		key := row.Provider + "\x00" + row.Account
		i, exists := index[key]
		if !exists {
			i = len(out)
			index[key] = i
			out = append(out, Account{Provider: row.Provider, Account: row.Account})
		}
		account := &out[i]
		if row.Window == "7d" {
			account.UsedPct, account.AsOf, account.ResetsAt = row.UsedPct, row.AsOf, row.ResetsAt
			account.WeeklyEvidence = row.Evidence
		} else {
			account.FiveHourUsedPct, account.FiveHourAsOf, account.FiveHourResetsAt = row.UsedPct, row.AsOf, row.ResetsAt
			account.FiveHourEvidence, account.FiveHourSource = row.Evidence, row.Source
		}
	}
	return out
}

func fiveHourVerdict(account Account, now time.Time) (string, string) {
	if account.FiveHourUsedPct == nil {
		if account.FiveHourEvidence == usagefleet.EvidenceNotApplicable {
			return "not_applicable", "This account is reported to have no five-hour window."
		}
		return "unknown", "Five-hour usage is not reported."
	}
	used := *account.FiveHourUsedPct
	if math.IsNaN(used) || math.IsInf(used, 0) || used < 0 || used > 100 {
		return "unknown", "Five-hour usage is not a valid percentage."
	}
	stamp, err := time.Parse(time.RFC3339, account.FiveHourAsOf)
	if err != nil || stamp.After(now) {
		return "unknown", "Five-hour evidence has no valid observation time."
	}
	if now.Sub(stamp) > usagefleet.CacheStaleAfter {
		return "stale", "Five-hour evidence is older than the usage cache freshness limit."
	}
	reset, err := time.Parse(time.RFC3339, account.FiveHourResetsAt)
	if err != nil || !reset.After(now) {
		return "unknown", "Five-hour reset is missing or elapsed; a fresh window observation is needed."
	}
	// Reuse the shared near-limit boundary, also the built-in five_hour
	// threshold in limitpolicy. Reporting busy does not reroute or stop a run.
	if used >= usagefleet.LimitNearPct {
		return "busy", fmt.Sprintf("Five-hour usage has reached the %.0f percent near-limit threshold.", usagefleet.LimitNearPct)
	}
	return "available", "Five-hour evidence reports headroom."
}

// Count only recorded account bindings with verified PID and birth time.
// Native chat-started helpers have no distinct ledger row today; do not infer
// them from arbitrary tool or shell child processes, or invent a zero count.
func accountLaneCounts(accounts []Account, ledger chatlanes.Snapshot, processMatches func(int, string) bool) []Account {
	coverage := ledger.SourceStatus
	if coverage == "" {
		coverage = "unknown"
	}
	identities := map[string]string{}
	bindings := map[string]Account{}
	if ledger.SourceStatus == chatlanes.SourceAvailable {
		if len(ledger.Warnings) > 0 {
			coverage = "partial"
		}
		for _, lane := range ledger.Lanes {
			if !laneid.MatchesProcess(lane, processMatches) {
				coverage = "partial"
				continue
			}
			if lane.Agent == nil || lane.Account == nil || *lane.Agent == "" || *lane.Account == "" {
				coverage = "partial"
				continue
			}
			identity := strconv.FormatInt(*lane.PID, 10) + "\x00" + *lane.Lstart
			provider := *lane.Agent
			if canonical, err := agentaccount.ProviderFor(provider); err == nil {
				provider = canonical.Name
			}
			key := provider + "\x00" + *lane.Account
			if previous, exists := identities[identity]; exists && previous != key {
				identities[identity] = ""
				coverage = "partial"
				continue
			}
			identities[identity] = key
			bindings[key] = Account{Provider: provider, Account: *lane.Account}
		}
	}
	counts := map[string]int{}
	for _, key := range identities {
		if key != "" {
			counts[key]++
		}
	}
	seen := map[string]bool{}
	for i := range accounts {
		seen[accounts[i].Provider+"\x00"+accounts[i].Account] = true
	}
	for key, binding := range bindings {
		if !seen[key] {
			accounts = append(accounts, binding)
		}
	}
	for i := range accounts {
		account := &accounts[i]
		account.LiveLaneCoverage, account.HelpersCoverage = coverage, "unknown"
		account.LiveLanes = nil
		if ledger.SourceStatus == chatlanes.SourceAvailable {
			n := counts[account.Provider+"\x00"+account.Account]
			account.LiveLanes = &n
		}
	}
	return accounts
}
