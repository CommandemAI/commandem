package main

// Shared provider/Profile run-accounting vocabulary for Stats, tokens, and
// cost. This layer uses only provider receipts; archive-derived Claude token
// detail remains a separately labelled analysis so it cannot be double-counted
// with run telemetry or mistaken for a provider invoice.

import (
	"github.com/CommandemAI/commandem/internal/codexprice"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/providerparity"
)

type providerRunAccounting struct {
	Identity providerparity.Identity `json:"identity"`
	Runs     int                     `json:"runs"`
	Tokens   statsQuantity           `json:"tokens"`
	Cost     statsQuantity           `json:"cost"`
	Gaps     []string                `json:"gaps,omitempty"`
}

// collectProviderRunAccounting groups finished-run receipts by their exact
// provider/Profile owner. project == "" means all projects. Configured
// identities with no receipts remain visible as unknown, never observed zero.
func collectProviderRunAccounting(project string, since time.Time) []providerRunAccounting {
	rows := map[string]*providerRunAccounting{}
	key := func(provider, profile string) string { return provider + "\x00" + profile }
	add := func(provider, profile string, gaps ...string) *providerRunAccounting {
		owner := key(provider, profile)
		if row := rows[owner]; row != nil {
			row.Gaps = append(row.Gaps, gaps...)
			return row
		}
		row := &providerRunAccounting{
			Identity: providerparity.Identity{Provider: provider, Profile: profile},
			Tokens:   statsQuantity{Evidence: statsUnknown},
			Cost:     statsQuantity{Evidence: statsUnknown},
			Gaps:     append([]string(nil), gaps...),
		}
		rows[owner] = row
		return row
	}

	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles, err := agentaccount.StorageProfiles(provider)
		if err != nil {
			add(provider, agentaccount.DefaultName, "Profile inventory unavailable: "+err.Error())
			continue
		}
		for _, profile := range profiles {
			add(provider, profile.Name)
		}
	}
	add("local", agentaccount.DefaultName)

	receipts, receiptErr := agents.RecentReceipts(0)
	byOwner := map[string][]agents.Receipt{}
	for _, receipt := range receipts {
		if project != "" && receipt.Project != project {
			continue
		}
		if !since.IsZero() && receipt.FinishedAt.Before(since) {
			continue
		}
		provider := strings.ToLower(strings.TrimSpace(receipt.Agent))
		if !statsProvider(provider) {
			provider = "unknown"
		}
		profile := strings.TrimSpace(receipt.Account)
		if profile == "" {
			profile = "unknown"
		}
		add(provider, profile)
		owner := key(provider, profile)
		byOwner[owner] = append(byOwner[owner], receipt)
	}

	out := make([]providerRunAccounting, 0, len(rows))
	for owner, row := range rows {
		econ := receiptEconomics(byOwner[owner])
		row.Runs = econ.Runs
		row.Tokens.ReportedRuns = econ.TokenReportedRuns
		row.Tokens.UnknownRuns = econ.TokenUnknownRuns
		row.Tokens.Partial = econ.TokenReportedRuns > 0 && econ.TokenUnknownRuns > 0
		if econ.TokenReportedRuns > 0 {
			row.Tokens.Evidence = statsReported
			row.Tokens.InputTokens = statsInt64Ptr(econ.InputTokens)
			row.Tokens.OutputTokens = statsInt64Ptr(econ.OutputTokens)
		}
		row.Cost.ReportedRuns = econ.CostReportedRuns
		row.Cost.UnknownRuns = econ.CostUnknownRuns
		row.Cost.Partial = econ.CostReportedRuns > 0 && econ.CostUnknownRuns > 0
		if econ.CostReportedRuns > 0 {
			row.Cost.Evidence = statsReported
			row.Cost.USD = statsFloat64Ptr(econ.CostUSD)
		}
		if usd, n, unk := estimateReceipts(byOwner[owner]); n > 0 || unk > 0 {
			row.Cost.EstUSD, row.Cost.EstRuns, row.Cost.EstUnknownRuns = usd, n, unk
			row.Cost.EstBasis = "list price from reported tokens; receipts record no cache split"
		}
		if receiptErr != nil {
			row.Gaps = append(row.Gaps, "Run receipts unavailable: "+receiptErr.Error())
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		pi, pj := statsProviderOrder(out[i].Identity.Provider), statsProviderOrder(out[j].Identity.Provider)
		if pi != pj {
			return pi < pj
		}
		if out[i].Identity.Profile == agentaccount.DefaultName {
			return out[j].Identity.Profile != agentaccount.DefaultName
		}
		if out[j].Identity.Profile == agentaccount.DefaultName {
			return false
		}
		return strings.ToLower(out[i].Identity.Profile) < strings.ToLower(out[j].Identity.Profile)
	})
	return out
}

// estimateReceipts sums the list-price estimate over receipts that reported
// tokens but no dollar cost (Codex on a subscription). runs counts priced
// receipts; unknown counts Codex receipts whose model has no listed price.
// Display only: never an input to a budget cap.
func estimateReceipts(rs []agents.Receipt) (usd *float64, runs, unknown int) {
	for _, r := range rs {
		if r.CostUSD > 0 {
			continue
		}
		est := codexprice.Estimate(r.Agent, r.Model, r.ActualModel, r.InTokens, r.InCachedTokens, r.OutTokens)
		switch {
		case est.USD != nil:
			v := *est.USD
			if usd != nil {
				v += *usd
			}
			usd = &v
			runs++
		case est.State == codexprice.StateUnknownModel || est.State == codexprice.StateNoSplit:
			unknown++
		}
	}
	return
}
