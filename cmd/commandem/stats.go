package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/providerparity"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

type statsEvidence string

const (
	statsReported  statsEvidence = "reported"
	statsEstimated statsEvidence = "estimated"
	statsUnknown   statsEvidence = "unknown"
)

// statsQuantity never serializes an absent measurement as zero. Estimated is
// part of the wire vocabulary because the legacy transcript cost command uses
// estimates, but cross-provider Stats deliberately consumes reported receipts
// only; it does not invent a shared price table.
type statsQuantity struct {
	Evidence     statsEvidence `json:"evidence"`
	InputTokens  *int64        `json:"input_tokens,omitempty"`
	OutputTokens *int64        `json:"output_tokens,omitempty"`
	USD          *float64      `json:"usd,omitempty"`
	ReportedRuns int           `json:"reported_runs"`
	UnknownRuns  int           `json:"unknown_runs"`
	Partial      bool          `json:"partial,omitempty"`
}

type statsArchive struct {
	Evidence statsEvidence `json:"evidence"`
	Sessions *int          `json:"sessions,omitempty"`
	Messages *int          `json:"messages,omitempty"`
	Partial  bool          `json:"partial,omitempty"`
}

type providerProjectStats struct {
	Identity providerparity.Identity `json:"identity"`
	Archive  statsArchive            `json:"archive"`
	Runs     int                     `json:"runs"`
	Tokens   statsQuantity           `json:"tokens"`
	Cost     statsQuantity           `json:"cost"`
	Gaps     []string                `json:"gaps,omitempty"`
}

// projectStats is the JSON shape `commandem stats --json` emits and the
// window's Stats tab decodes.
type projectStats struct {
	Project string `json:"project"`
	Git     struct {
		IsRepo       bool   `json:"is_repo"`
		Branch       string `json:"branch"`
		Commits      int    `json:"commits"`
		TrackedFiles int    `json:"tracked_files"`
	} `json:"git"`
	Claude    claude.Stats           `json:"claude"`
	Providers []providerProjectStats `json:"providers"`
}

// cmdStats reports per-project provider/Profile archive inventory, reported
// run token/cost evidence, plus cheap git facts (commits, tracked files).
// Read-only. LOC is deliberately
// omitted — an accurate count is language-dependent and expensive
// (cloc-class); commits + tracked files are O(1)-ish and honest.
func cmdStats(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem stats` requires a single project pattern.")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}

	var st projectStats
	st.Project = cfg.Name

	cl, err := claude.Aggregate(cfg.WorkingDir)
	if err == nil {
		st.Claude = cl
	}
	st.Providers = collectProviderStats(cfg.Name, cfg.WorkingDir)

	if b := gitOut(cfg.WorkingDir, "rev-parse", "--is-inside-work-tree"); b == "true" {
		st.Git.IsRepo = true
		st.Git.Branch = gitOut(cfg.WorkingDir, "rev-parse", "--abbrev-ref", "HEAD")
		if n, e := strconv.Atoi(gitOut(cfg.WorkingDir, "rev-list", "--count", "HEAD")); e == nil {
			st.Git.Commits = n
		}
		if ls := gitOut(cfg.WorkingDir, "ls-files"); ls != "" {
			st.Git.TrackedFiles = len(strings.Split(ls, "\n"))
		}
	}

	if jsonOut {
		return emitJSON(st)
	}
	fmt.Printf("Stats for %s\n\n", cfg.Name)
	for _, p := range st.Providers {
		fmt.Printf("  %s · %s\n", displayProvider(p.Identity.Provider), p.Identity.Profile)
		printArchiveStats(p.Archive)
		fmt.Printf("    runs                %d\n", p.Runs)
		printTokenStats(p.Tokens)
		printCostStats(p.Cost)
		for _, gap := range p.Gaps {
			fmt.Printf("    note                %s\n", gap)
		}
	}
	if st.Git.IsRepo {
		fmt.Println("  Git")
		fmt.Printf("    branch              %s\n", st.Git.Branch)
		fmt.Printf("    commits             %d\n", st.Git.Commits)
		fmt.Printf("    tracked files       %d\n", st.Git.TrackedFiles)
	}
	return 0
}

func displayProvider(provider string) string {
	if provider == "" {
		return "Unknown provider"
	}
	return strings.ToUpper(provider[:1]) + provider[1:]
}

func printArchiveStats(a statsArchive) {
	if a.Evidence == statsUnknown || a.Sessions == nil || a.Messages == nil {
		fmt.Println("    archive             unavailable")
		return
	}
	partial := ""
	if a.Partial {
		partial = " (partial)"
	}
	fmt.Printf("    sessions            %d%s\n", *a.Sessions, partial)
	fmt.Printf("    messages            %d%s\n", *a.Messages, partial)
}

func printTokenStats(q statsQuantity) {
	if q.Evidence == statsUnknown || q.InputTokens == nil || q.OutputTokens == nil {
		fmt.Println("    tokens              not reported")
		return
	}
	partial := ""
	if q.Partial {
		partial = fmt.Sprintf(" (%d run(s) unreported)", q.UnknownRuns)
	}
	fmt.Printf("    input tokens        %s%s\n", commifyInt64(*q.InputTokens), partial)
	fmt.Printf("    output tokens       %s%s\n", commifyInt64(*q.OutputTokens), partial)
}

func printCostStats(q statsQuantity) {
	if q.Evidence == statsUnknown || q.USD == nil {
		fmt.Println("    cost                not reported")
		return
	}
	partial := ""
	if q.Partial {
		partial = fmt.Sprintf(" (%d run(s) unreported)", q.UnknownRuns)
	}
	fmt.Printf("    cost                $%.4f%s\n", *q.USD, partial)
}

func collectProviderStats(project, workingDir string) []providerProjectStats {
	rows := make(map[string]*providerProjectStats)
	receiptsByOwner := make(map[string][]agents.Receipt)
	key := func(provider, profile string) string { return provider + "\x00" + profile }
	add := func(provider, profile string, archive statsArchive, gaps ...string) {
		id := providerparity.Identity{Provider: provider, Profile: profile}
		rows[key(provider, profile)] = &providerProjectStats{
			Identity: id,
			Archive:  archive,
			Tokens:   statsQuantity{Evidence: statsUnknown},
			Cost:     statsQuantity{Evidence: statsUnknown},
			Gaps:     append([]string(nil), gaps...),
		}
	}

	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles, err := agentaccount.StorageProfiles(provider)
		if err != nil {
			add(provider, agentaccount.DefaultName, statsArchive{Evidence: statsUnknown}, "Profile inventory unavailable: "+err.Error())
			continue
		}
		for _, profile := range profiles {
			archive, gap := providerArchiveStats(provider, profile.Home, workingDir)
			if gap == "" {
				add(provider, profile.Name, archive)
			} else {
				add(provider, profile.Name, archive, gap)
			}
		}
	}
	archive, gap := providerArchiveStats("local", "", workingDir)
	if gap == "" {
		add("local", agentaccount.DefaultName, archive)
	} else {
		add("local", agentaccount.DefaultName, archive, gap)
	}

	receipts, receiptErr := agents.RecentReceipts(0)
	for _, receipt := range receipts {
		if receipt.Project != project {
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
		row := rows[key(provider, profile)]
		if row == nil {
			add(provider, profile, statsArchive{Evidence: statsUnknown}, "No matching configured archive Profile.")
		}
		owner := key(provider, profile)
		receiptsByOwner[owner] = append(receiptsByOwner[owner], receipt)
	}
	if receiptErr != nil {
		for _, row := range rows {
			row.Gaps = append(row.Gaps, "Run receipts unavailable: "+receiptErr.Error())
		}
	}

	out := make([]providerProjectStats, 0, len(rows))
	for owner, row := range rows {
		// Reuse the receipt report's established accounting seam. In
		// particular, historical zero-valued receipts remain UNKNOWN because
		// those rows did not persist an observed-zero bit.
		econ := receiptEconomics(receiptsByOwner[owner])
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

func statsProvider(provider string) bool {
	for _, known := range providerparity.Providers {
		if provider == known {
			return true
		}
	}
	return false
}

func statsProviderOrder(provider string) int {
	for i, known := range providerparity.Providers {
		if provider == known {
			return i
		}
	}
	return len(providerparity.Providers)
}

func providerArchiveStats(provider, home, workingDir string) (statsArchive, string) {
	sessions, messages, partial, err := 0, 0, false, error(nil)
	switch provider {
	case "claude":
		var listed []claude.Session
		listed, err = claude.SessionsAt(home, workingDir)
		sessions = len(listed)
		for _, session := range listed {
			messages += session.Messages
		}
	case "codex":
		var listed []codex.ListedSession
		listed, err = codex.ListSessionsAt(home, workingDir)
		sessions = len(listed)
		for _, session := range listed {
			messages += session.Messages
			partial = partial || session.MessagesTruncated
		}
	case "gemini":
		var listed []gemini.ListedSession
		listed, err = gemini.ListSessionsAt(home, workingDir)
		sessions = len(listed)
		for _, session := range listed {
			messages += session.Messages
			partial = partial || session.MessagesTruncated
		}
	case "local":
		var listed []localchat.ListedSession
		listed, err = localchat.ListSessionInfo(workingDir)
		sessions = len(listed)
		for _, session := range listed {
			messages += session.Messages
			partial = partial || session.MessagesTruncated
		}
	default:
		return statsArchive{Evidence: statsUnknown}, "Archive provider is unknown."
	}
	if err != nil {
		return statsArchive{Evidence: statsUnknown}, "Archive inventory unavailable: " + err.Error()
	}
	return statsArchive{Evidence: statsReported, Sessions: statsIntPtr(sessions), Messages: statsIntPtr(messages), Partial: partial}, ""
}

func statsIntPtr(v int) *int             { return &v }
func statsInt64Ptr(v int64) *int64       { return &v }
func statsFloat64Ptr(v float64) *float64 { return &v }

// gitOut runs a git subcommand in dir and returns trimmed stdout, or
// "" on any error (non-repo, git missing) — callers treat "" as N/A.
func gitOut(dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// commifyInt64 groups thousands so large token counts stay readable.
func commifyInt64(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre > 0 {
		b.WriteString(s[:pre])
		if len(s) > pre {
			b.WriteByte(',')
		}
	}
	for i := pre; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte(',')
		}
	}
	return b.String()
}
