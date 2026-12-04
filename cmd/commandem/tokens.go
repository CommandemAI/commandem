package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

type archiveAccountingAnalysis struct {
	Provider      string        `json:"provider"`
	Profiles      []string      `json:"profiles"`
	TokenEvidence statsEvidence `json:"token_evidence"`
	CostEvidence  statsEvidence `json:"cost_evidence"`
	Partial       bool          `json:"partial,omitempty"`
	Gaps          []string      `json:"gaps,omitempty"`
}

type tokenCLIReport struct {
	tokens.Report
	Providers []providerRunAccounting   `json:"providers"`
	Analysis  archiveAccountingAnalysis `json:"archive_analysis"`
	// AllAgents is additive and present only with --all-agents. It is the
	// event-windowed, de-duplicated, project-attributed usage of every agent
	// whose archive commandem can read; the fields above keep their meaning.
	AllAgents *tokens.ArchiveReport `json:"all_agents,omitempty"`
	// Receipts is additive and present only with --all-agents --archive-only:
	// run-reported tokens, cost, turns and duration by Mission and by run.
	Receipts *tokenReceiptsReport `json:"receipts,omitempty"`
}

// MarshalJSON omits Since when zero (no --period given) instead of
// rendering the Go zero sentinel -- see tokens.Report's matching note for
// why this lives here (the actual non-embedded output type) rather than on
// tokens.Report itself.
func (r tokenCLIReport) MarshalJSON() ([]byte, error) {
	type wire tokenCLIReport
	return json.Marshal(struct {
		wire
		Since *time.Time `json:"since,omitempty"`
	}{
		wire:  wire(r),
		Since: wiretime.Ptr(r.Report.Since),
	})
}

// cmdTokens is the token-usage analysis verb: token spend by project, by
// session (task), by model, and overall, with cache-aware per-model cost.
// Distinct from `cost` (a single per-project dollar rollup): `tokens` is the
// breakdown -- which task/model burns the most and how cache-efficient it is.
func cmdTokens(cmd *cobra.Command, args []string) int {
	period, _ := cmd.Flags().GetString("period")
	jsonOut, _ := cmd.Flags().GetBool("json")
	bySession, _ := cmd.Flags().GetBool("by-session")
	byModel, _ := cmd.Flags().GetBool("by-model")
	allAgents, _ := cmd.Flags().GetBool("all-agents")
	cacheOnly, _ := cmd.Flags().GetBool("cache-only")
	archiveOnly, _ := cmd.Flags().GetBool("archive-only")
	top, _ := cmd.Flags().GetInt("top")
	if cacheOnly && !allAgents {
		fmt.Fprintln(os.Stderr, "commandem: --cache-only applies to --all-agents.")
		return 2
	}
	if archiveOnly && !allAgents {
		fmt.Fprintln(os.Stderr, "commandem: --archive-only applies to --all-agents.")
		return 2
	}
	if top <= 0 {
		top = 20
	}

	var since time.Time
	if period != "" {
		var err error
		since, err = parsePeriod(period)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
	}

	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem tokens` accepts zero or one project pattern.")
		return 2
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// Resolve the scan set: one project (if a pattern is given) or all.
	var projects []tokens.Project
	var projectGaps []string
	scope := ""
	if len(args) == 1 {
		p, code := resolveProject(args[0])
		if p == nil {
			return code
		}
		projects, projectGaps = claudeTokenProjects(p.Name, p.WorkingDir)
		scope = p.Name
		// A single project defaults to its by-session breakdown (the useful
		// "which task cost what" view); --by-model still overrides.
		if !byModel {
			bySession = true
		}
	} else {
		for _, c := range configs {
			rows, gaps := claudeTokenProjects(c.Name, c.WorkingDir)
			projects = append(projects, rows...)
			projectGaps = append(projectGaps, gaps...)
		}
	}

	var rep tokens.Report
	var analysis archiveAccountingAnalysis
	if cacheOnly || archiveOnly {
		// --cache-only must read no transcript at all, so the legacy session
		// analysis (which parses Claude transcripts) is skipped and disclosed;
		// --archive-only skips it too, as all_agents supersedes it.
		flag := "--cache-only"
		if !cacheOnly {
			flag = "--archive-only"
		}
		rep = tokens.Report{Since: since, ByProject: []tokens.Row{}, BySession: []tokens.Row{}, ByModel: []tokens.Row{}}
		analysis = archiveAccountingAnalysis{
			Provider: "claude", TokenEvidence: statsUnavailable, CostEvidence: statsUnavailable,
			Partial: true, Gaps: []string{"legacy transcript analysis skipped under " + flag + "; use all_agents"},
		}
	} else {
		rep = tokens.Build(projects, since)
		analysis = archiveAnalysis(rep.Sources, projectGaps)
	}
	rep.Period = period
	providerRows := collectProviderRunAccounting(scope, since)

	var archive *tokens.ArchiveReport
	if allAgents {
		a := tokens.BuildArchive(allAgentsOptions(configs, scope, since, period, cacheOnly))
		archive = &a
	}

	var receipts *tokenReceiptsReport
	if archiveOnly {
		r := buildTokenReceipts(since, period, scope)
		receipts = &r
	}

	if jsonOut {
		return emitJSON(tokenCLIReport{Report: rep, Providers: providerRows, Analysis: analysis, AllAgents: archive, Receipts: receipts})
	}

	renderProviderTokens(providerRows, scope, period)
	renderTokens(rep, analysis, scope, period, top, bySession, byModel)
	if archive != nil {
		renderAllAgents(*archive)
	}
	return 0
}

// archiveNotReadAgents are agents commandem dispatches to that keep no local
// token record it can read. They are reported "not_read" (unknown), never zero.
var archiveNotReadAgents = []tokens.ArchiveNotRead{
	{Name: "aider"}, {Name: "copilot"}, {Name: "goose"}, {Name: "grok"}, {Name: "muse"},
	{Name: "antigravity", Reason: "its per-conversation transcript.jsonl carries per-step tokens but no working directory, so usage cannot be attributed to a project (and per-step vs cumulative semantics are unverified)"},
}

// allAgentsOptions assembles the archive roots from the account registries, so
// every registered Profile home is read (not a glob of the filesystem).
func allAgentsOptions(configs []registry.ProjectConfig, scope string, since time.Time, period string, cacheOnly bool) tokens.ArchiveOptions {
	opt := tokens.ArchiveOptions{
		Scope: scope, Since: since, Period: period, CacheOnly: cacheOnly, NotRead: archiveNotReadAgents,
	}
	for _, c := range configs {
		opt.Projects = append(opt.Projects, tokens.ArchiveProject{Name: c.Name, WorkingDir: c.WorkingDir, Tags: c.Tags})
	}
	for _, agent := range []string{"claude", "codex", "gemini"} {
		profiles, err := agentaccount.StorageProfiles(agent)
		if err != nil {
			opt.InventoryGaps = append(opt.InventoryGaps, tokens.ArchiveCoverage{
				Provider: agent, Evidence: "unknown", Partial: true,
				Gaps: []string{"Profile inventory unavailable: " + err.Error()},
			})
			continue
		}
		for _, p := range profiles {
			opt.Roots = append(opt.Roots, tokens.ArchiveRoot{Provider: agent, Profile: p.Name, Home: p.Home})
		}
	}
	// Local chat keeps one store for the machine (no Profiles): its turns save
	// the token counts the model server reported.
	opt.Roots = append(opt.Roots, tokens.ArchiveRoot{Provider: "local", Profile: agentaccount.DefaultName, Home: support.Path("localchat")})
	return opt
}

func renderAllAgents(r tokens.ArchiveReport) {
	span := "all time"
	if r.Period != "" {
		span = "last " + r.Period
	}
	title := "All agents"
	if r.Scope != "" {
		title += " for " + r.Scope
	}
	fmt.Printf("%s (%s, event-windowed, de-duplicated)\n\n", title, span)
	for _, a := range r.ByAgent {
		cost := "cost unknown"
		if a.EstCostUSD != nil {
			cost = fmt.Sprintf("~$%.2f est", *a.EstCostUSD)
		}
		fmt.Printf("  %-30s %14s tok  %3.0f%% cache-read  %s\n",
			a.Provider+"@"+a.Profile+" ("+a.Stream+")", commifyInt64(a.Tokens), a.CacheReadShare*100, cost)
	}
	fmt.Printf("\n  Total: %s tokens  %d transcripts  (%.0f%% cache-read)\n",
		commifyInt64(r.Total.Tokens), r.Total.Transcripts, r.Total.CacheReadShare*100)
	if r.Unattributed.Tokens > 0 {
		fmt.Printf("  Unattributed (no project owns it): %s tokens\n", commifyInt64(r.Unattributed.Tokens))
	}
	for _, c := range r.Coverage {
		if c.Evidence == "reported" && !c.Partial {
			continue
		}
		fmt.Printf("  coverage: %s@%s %s", c.Provider, c.Profile, c.Evidence)
		if len(c.Gaps) > 0 {
			fmt.Printf(" (%s)", c.Gaps[0])
		}
		fmt.Println()
	}
	fmt.Println("  " + r.CostNote)
	fmt.Println()
}

func claudeTokenProjects(name, workingDir string) ([]tokens.Project, []string) {
	profiles, err := agentaccount.StorageProfiles("claude")
	if err != nil {
		return nil, []string{"Claude Profile inventory unavailable: " + err.Error()}
	}
	rows := make([]tokens.Project, 0, len(profiles))
	for _, profile := range profiles {
		rows = append(rows, tokens.Project{
			Name: name, WorkingDir: workingDir, Provider: "claude",
			Profile: profile.Name, Home: profile.Home,
		})
	}
	return rows, nil
}

func archiveAnalysis(sources []tokens.Source, initialGaps []string) archiveAccountingAnalysis {
	analysis := archiveAccountingAnalysis{
		Provider: "claude", TokenEvidence: statsUnavailable,
		CostEvidence: statsUnavailable, Gaps: append([]string(nil), initialGaps...),
	}
	profiles := map[string]bool{}
	reported := 0
	for _, source := range sources {
		if source.Profile != "" {
			profiles[source.Profile] = true
		}
		if source.Evidence == string(statsReported) {
			reported++
		} else {
			analysis.Partial = true
		}
		if source.Partial {
			analysis.Partial = true
		}
		if source.Gap != "" {
			analysis.Gaps = append(analysis.Gaps,
				fmt.Sprintf("%s@%s/%s: %s", source.Provider, source.Profile, source.Project, source.Gap))
		}
	}
	for profile := range profiles {
		analysis.Profiles = append(analysis.Profiles, profile)
	}
	sortStringsFold(analysis.Profiles)
	if reported > 0 {
		analysis.TokenEvidence = statsReported
		analysis.CostEvidence = statsEstimated
		analysis.Partial = analysis.Partial || reported < len(sources)
	} else if len(sources) > 0 {
		analysis.TokenEvidence = statsUnknown
	}
	return analysis
}

func sortStringsFold(values []string) {
	sort.Slice(values, func(i, j int) bool { return strings.ToLower(values[i]) < strings.ToLower(values[j]) })
}

func renderProviderTokens(rows []providerRunAccounting, scope, period string) {
	span := "all time"
	if period != "" {
		span = "last " + period
	}
	title := "Provider/Profile run tokens"
	if scope != "" {
		title += " for " + scope
	}
	fmt.Printf("%s (%s)\n\n", title, span)
	shown := 0
	for _, row := range rows {
		if row.Runs == 0 {
			continue
		}
		shown++
		owner := row.Identity.Provider + "@" + row.Identity.Profile
		if row.Tokens.InputTokens == nil || row.Tokens.OutputTokens == nil {
			fmt.Printf("  %-28s tokens not reported · %d run(s)\n", owner, row.Runs)
			continue
		}
		total := *row.Tokens.InputTokens + *row.Tokens.OutputTokens
		suffix := "reported"
		if row.Tokens.Partial {
			suffix = fmt.Sprintf("reported; %d run(s) unknown", row.Tokens.UnknownRuns)
		}
		fmt.Printf("  %-28s %10s tok · %s\n", owner, commifyInt64(total), suffix)
	}
	if shown == 0 {
		fmt.Println("  No finished runs with provider-reported token telemetry.")
	}
	fmt.Println()
}

// renderTokens prints the human view. Default is the by-project rollup; flags
// switch to the by-session (task) or by-model breakdown.
func renderTokens(rep tokens.Report, analysis archiveAccountingAnalysis, scope, period string, top int, bySession, byModel bool) {
	span := "all time"
	if period != "" {
		span = "last " + period
	}
	title := "Claude archive token analysis"
	if scope != "" {
		title += " for " + scope
	}
	fmt.Printf("%s (%s)\n\n", title, span)

	if analysis.TokenEvidence == statsUnavailable || analysis.TokenEvidence == statsUnknown {
		fmt.Printf("  Token evidence %s; archive totals are not available.\n", analysis.TokenEvidence)
		for _, gap := range analysis.Gaps {
			fmt.Printf("  note: %s\n", gap)
		}
		return
	}
	if rep.Total.Turns == 0 {
		fmt.Println("  No reported Claude archive token usage found.")
		return
	}
	if analysis.Partial {
		fmt.Println("  Coverage is partial; unreadable Profile/project sources are excluded.")
		for _, gap := range analysis.Gaps {
			fmt.Printf("  note: %s\n", gap)
		}
		fmt.Println()
	}

	switch {
	case byModel:
		fmt.Println("  By model")
		for _, r := range rep.ByModel {
			printTokenRow(r.Label, r)
		}
	case bySession:
		fmt.Println("  By session (task)")
		rows := rep.BySession
		if len(rows) > top {
			rows = rows[:top]
		}
		for _, r := range rows {
			label := r.Label
			if r.Profile != "" {
				label = r.Profile + ": " + label
			}
			if scope == "" {
				label = r.Project + ": " + label
			}
			printTokenRow(clip(label, 40), r)
		}
		if len(rep.BySession) > top {
			fmt.Printf("  ... and %d more sessions (use -n to show more)\n", len(rep.BySession)-top)
		}
	default:
		fmt.Println("  By project")
		for _, r := range rep.ByProject {
			printTokenRow(r.Label, r)
		}
	}

	fmt.Println()
	t := rep.Total
	fmt.Printf("  Total: $%.2f  %s tokens  %d sessions  %d turns  (%.0f%% from cache)\n",
		t.CostUSD, commifyInt64(t.Usage.Total()), t.Sessions, t.Turns, t.CacheHitRate()*100)
	fmt.Println()
	fmt.Println("  (tokens reported by Claude archives; cost estimated vs published list pricing,")
	fmt.Println("   cache-aware + per-model; this is separate from provider-reported run cost;")
	fmt.Println("   on a flat-rate plan actual spend differs -- use it for relative analysis)")
}

// printTokenRow prints one aligned row: label, cost, total tokens, cache-hit%.
func printTokenRow(label string, r tokens.Row) {
	fmt.Printf("  %-42s $%8.2f  %10s tok  %3.0f%% cache\n",
		label, r.CostUSD, commifyInt64(r.Usage.Total()), r.CacheHitRate()*100)
}
