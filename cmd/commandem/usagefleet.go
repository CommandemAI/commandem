package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

// The fleet-usage derivation lives in internal/usagefleet. This file keeps the
// verb-layer sources it cannot own (statusline cache parser, CLI canary) and
// the text renderer.

func fleetSources(codex func() ([]agentaccount.Profile, error)) usagefleet.Sources {
	return usagefleet.Sources{ClaudeUsage: loadClaudeRealUsageForAccount, GeminiCanary: func() string { return cliCanary("gemini") }, CodexProfiles: codex}
}

func readFleetUsage(now time.Time) fleetUsageReport {
	return readFleetUsageContext(context.Background(), now)
}

func readFleetUsageContext(ctx context.Context, now time.Time) fleetUsageReport {
	return readFleetUsageMode(ctx, now, false)
}

// readFleetUsageCached never recomputes the 7-day token estimate (Week uses it).
func readFleetUsageCached(now time.Time) fleetUsageReport {
	return readFleetUsageMode(context.Background(), now, true)
}

// readFleetUsageNoProbe answers from caches alone (see usagefleet.Read).
func readFleetUsageNoProbe(now time.Time) fleetUsageReport {
	return readFleetUsageWith(context.Background(), now, true, true)
}

func readFleetUsageMode(ctx context.Context, now time.Time, cacheOnly bool) fleetUsageReport {
	return readFleetUsageWith(ctx, now, cacheOnly, false)
}

func readFleetUsageWith(ctx context.Context, now time.Time, cacheOnly, noProbe bool) fleetUsageReport {
	return usagefleet.Read(ctx, now, cacheOnly, noProbe, fleetSources(nil))
}

func readFleetUsageWithCodexSource(ctx context.Context, now time.Time, cacheOnly, noProbe bool,
	source func() ([]agentaccount.Profile, error)) fleetUsageReport {
	return usagefleet.Read(ctx, now, cacheOnly, noProbe, fleetSources(source))
}

func printFleetUsage(rep fleetUsageReport, now time.Time) {
	if rep.Cache != nil {
		fmt.Printf("cache %s: %s\n", rep.Cache.State, rep.Cache.Detail)
	}
	for _, r := range rep.ByRole {
		fmt.Printf("role=%s 7d $%.2f (reported receipts)\n", r.Role, r.CostUSD)
	}
	for _, r := range rep.Rows {
		value := strings.ReplaceAll(r.Evidence, "_", " ")
		if value == "" {
			value = "unknown"
		}
		if r.UsedPct != nil {
			n := min(10, max(0, int(*r.UsedPct/10)))
			value = fmt.Sprintf("[%s%s] %.0f%%", strings.Repeat("#", n), strings.Repeat("-", 10-n), *r.UsedPct)
		}
		if r.AmountUSD != nil {
			value = fmt.Sprintf("$%.2f", *r.AmountUSD)
		}
		reset := ""
		if t, e := time.Parse(time.RFC3339, r.ResetsAt); e == nil {
			if t.After(now) {
				reset = "resets in " + shortDur(t.Sub(now))
			} else {
				reset = "reset; awaiting capture"
			}
		}
		freshness := "source age unknown"
		if r.Freshness != nil {
			freshness = fmt.Sprintf("source %ds old", *r.Freshness)
		}
		identity := r.Provider
		if r.Account != "" {
			identity += "/" + r.Account
		}
		fmt.Printf("%-22s %-12s %-7s %-19s %-23s %s | %s\n", identity, r.Kind, r.Window, value, reset, freshness, r.Source)
	}
	for _, g := range rep.SameAccount {
		names := make([]string, 0, len(g.Accounts))
		for _, a := range g.Accounts {
			names = append(names, g.Provider+"/"+a)
		}
		fmt.Printf("same account: %s share one sign-in (fingerprint %s), so they share one quota. %s\n",
			strings.Join(names, " and "), g.Fingerprint, g.OwnerStep)
	}
}
