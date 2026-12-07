package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/anthropicusage"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/usagefleet"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

// usageRow is one project's Claude usage; embedding flattens
// claude.Stats into the JSON ({name, sessions, user_messages, …}).
type usageRow struct {
	Name  string `json:"name"`
	Error string `json:"error,omitempty"`
	claude.Stats
}

// windowReport is consumption within the current rate-limit rolling
// window, derived from claude's own resets_at. Hard accounting of
// commandem-observed runs - NOT a quota percentage (no headroom API).
type windowReport struct {
	Type     string       `json:"type"`
	Status   string       `json:"status"`
	Overage  bool         `json:"overage"`
	ResetsAt string       `json:"resets_at"` // RFC3339
	Stale    bool         `json:"stale"`     // window already rolled
	Consumed claude.Stats `json:"consumed"`
	// Empirical estimate (phase 3). Nil until >=1 overage-flip has
	// ever been observed. PctUsed is an UPPER bound (vs the median
	// observed limit-hit) - commandem-observed proxy, not ground truth.
	Estimate *agents.QuotaEstimate `json:"estimate,omitempty"`
	PctUsed  int                   `json:"pct_used,omitempty"`
}

// windowLight is the headless-available "traffic light" for one rate-limit
// window: the three-state status (allowed / allowed_warning / rejected) + when
// it resets. Exact percentages now arrive headlessly on current Claude builds;
// this categorical signal remains compatible with older event shapes.
// chat/agent run's rate_limit_events, so the app can show a live session AND
// weekly light without an interactive terminal.
type windowLight struct {
	Type     string `json:"type"`   // five_hour | seven_day
	Status   string `json:"status"` // allowed | allowed_warning | rejected
	Overage  bool   `json:"overage"`
	ResetsAt string `json:"resets_at"` // RFC3339 UTC
	Stale    bool   `json:"stale"`     // window already rolled (no fresh event since)
}

// windowLabel is the human name for a rate-limit window type.
func windowLabel(t string) string {
	switch t {
	case "five_hour":
		return "Session (5h)"
	case "seven_day":
		return "Weekly (7d)"
	default:
		return t
	}
}

// statusLabel maps claude's three-state window status to plain words.
func statusLabel(status string) string {
	switch status {
	case "allowed", "":
		return "OK"
	case "allowed_warning":
		return "approaching limit"
	case "rejected":
		return "limit reached"
	default:
		return status
	}
}

// trafficLine renders one window's status + reset ("OK - resets Thu 7:00 PM
// (in 2h13m)"), or a stale note when the window already rolled.
func trafficLine(w windowLight) string {
	label := statusLabel(w.Status)
	if w.Overage {
		label += " (overage)"
	}
	if w.Stale {
		// The window ROLLED since the last recorded event, so the stored status
		// (e.g. "approaching limit") is a PRE-RESET reading and no longer true --
		// the window is fresh. Asserting the stale status read as "near the
		// limit" when there was actually headroom (owner report). Say it reset
		// and needs a refresh instead of repeating a dead status.
		return "reset since last check -- run a chat/agent to refresh the exact figure"
	}
	if reset, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
		if d := time.Until(reset); d > 0 {
			return fmt.Sprintf("%s - resets %s (in %s)",
				label, reset.Local().Format("Mon 3:04 PM"), shortDur(d))
		}
	}
	return label
}

// shortDur is a compact "2h13m" / "45m" duration for reset countdowns.
func shortDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

type usageReport struct {
	TotalsPartial bool          `json:"totals_partial,omitempty"`
	Total         claude.Stats  `json:"total"`
	Window        *windowReport `json:"window,omitempty"`
	// Both rate-limit windows (5h session + 7d weekly) as traffic lights,
	// sorted five_hour-then-seven_day. The live, headless-available usage
	// signal (see windowLight). Empty until a chat/agent run records one.
	Windows  []windowLight `json:"windows,omitempty"`
	Projects []usageRow    `json:"projects"`
	// Ground-truth subscription usage harvested by `commandem statusline`
	// (the REAL Claude /usage numbers). Nil unless the statusline is
	// installed and has fired; consumers prefer it over the estimate above.
	Real *claudeRealUsage `json:"claude,omitempty"`
	// Account names the claude Profile this report is scoped to. Additive +
	// omitempty: absent means the inherited default identity.
	Account string `json:"account,omitempty"`
	// AccountState is set only when the inherited Claude config root cannot be
	// mapped to a registered Profile. Such evidence is intentionally excluded
	// from Profile caches and proactive routing.
	AccountState string `json:"account_state,omitempty"`
	// Weekly activity analysis from claude's own stats-cache.json (the data
	// behind its in-app /usage). Nil when the cache is absent/unreadable.
	Activity      *activityReport `json:"activity,omitempty"`
	ActivityError string          `json:"activity_error,omitempty"`
	// GROUND-TRUTH API usage + cost from the Usage & Cost Admin API, for
	// accounts whose traffic is billed to a Claude Console ORGANIZATION.
	// Additive + omitempty: nil for everyone else, which is most people --
	// a Pro/Max subscription has no organization and therefore nothing here.
	// This is a DIFFERENT METER from everything above: it reports API
	// pay-as-you-go spend, never subscription rate-limit windows.
	Org *orgUsageReport `json:"org,omitempty"`
}

// orgUsageReport is the Admin API's answer, normalized for the wire.
type orgUsageReport struct {
	StartingAt    string           `json:"starting_at"`
	EndingAt      string           `json:"ending_at"`
	UncachedInput int64            `json:"uncached_input_tokens"`
	CachedInput   int64            `json:"cached_input_tokens"`
	CacheCreation int64            `json:"cache_creation_tokens"`
	Output        int64            `json:"output_tokens"`
	PerModel      map[string]int64 `json:"per_model,omitempty"`
	// CostUSD is a POINTER: the cost report is a separate endpoint, and a
	// plain 0 would be indistinguishable from "we did not ask" -- i.e. a
	// confident $0.00 that only means the call was skipped or failed.
	CostUSD *float64 `json:"cost_usd,omitempty"`
	// Err records why the fetch failed, so a missing section explains itself
	// instead of looking like "you spent nothing".
	Err string `json:"error,omitempty"`
}

// fetchOrgUsage reads the Admin API when a credential exists. Returns nil (no
// section, no noise) when there is none -- the quiet-skip doctrine: most users
// are subscription-only and nagging them to configure an org they do not have
// is the cry-wolf failure the deps preflight was just fixed for.
func fetchOrgUsage(days int) *orgUsageReport {
	if !anthropicusage.Available() {
		return nil
	}
	if days <= 0 || days > 31 {
		days = 7 // the endpoint caps 1d buckets at 31
	}
	to := time.Now().UTC()
	from := to.AddDate(0, 0, -days)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	c := anthropicusage.New()
	out := &orgUsageReport{
		StartingAt: from.Format(time.RFC3339), EndingAt: to.Format(time.RFC3339),
	}
	rep, err := c.Usage(ctx, from, to, "1d")
	if err != nil {
		out.Err = err.Error()
		return out
	}
	t := rep.Totals()
	out.UncachedInput, out.CachedInput = t.UncachedInput, t.CachedInput
	out.CacheCreation, out.Output, out.PerModel = t.CacheCreation, t.Output, t.PerModel
	// Cost is best-effort and SEPARATE: a usage report that succeeded is still
	// worth showing if billing is unavailable (the docs note Priority Tier
	// costs are excluded from this endpoint entirely).
	if usd, cerr := c.Cost(ctx, from, to); cerr == nil {
		out.CostUSD = &usd
	}
	return out
}

// activityReport is the weekly-usage-with-analysis derived from claude's
// stats-cache.json: the recent per-day activity, week-over-week totals, the
// per-model token split, and the hour/weekday patterns. Anchored to AsOf
// (the cache's lastComputedDate), NOT the wall clock -- the cache only
// recomputes on interactive claude use and can lag.
type activityReport struct {
	AsOf           string                 `json:"as_of"`
	RecentDays     []claude.DailyActivity `json:"recent_days"`
	Week           claude.DailyTotals     `json:"week"`
	PriorWeek      claude.DailyTotals     `json:"prior_week"`
	Models         []claude.ModelStat     `json:"models"`
	BusiestHour    int                    `json:"busiest_hour"`    // 0-23, -1 if unknown
	BusiestWeekday string                 `json:"busiest_weekday"` // "" if unknown
	LifetimeSess   int                    `json:"lifetime_sessions"`
	LifetimeMsgs   int                    `json:"lifetime_messages"`
	Since          string                 `json:"since"` // first session date (date only)
}

// buildActivityReport derives the analysis from the stats cache (nil in ->
// nil out, so the caller can attach it unconditionally).
func buildActivityReport(sc *claude.StatsCache) *activityReport {
	if sc == nil {
		return nil
	}
	week, prior := sc.WindowVsPrior(7)
	a := &activityReport{
		AsOf:         sc.LastComputedDate,
		RecentDays:   sc.Recent(7),
		Week:         week,
		PriorWeek:    prior,
		Models:       sc.TopModelsByOutput(),
		BusiestHour:  -1,
		LifetimeSess: sc.TotalSessions,
		LifetimeMsgs: sc.TotalMessages,
	}
	if h, _, ok := sc.BusiestHour(); ok {
		a.BusiestHour = h
	}
	if wd, _, ok := sc.BusiestWeekday(); ok {
		a.BusiestWeekday = wd.String()
	}
	if t, err := time.Parse(time.RFC3339, sc.FirstSessionDate); err == nil {
		a.Since = t.Format("2006-01-02")
	}
	return a
}

// quotaSample is one persisted ceiling observation: commandem-observed
// output tokens consumed in a past window UP TO the moment its
// included allowance was hit. Cached so each window is measured once.
type quotaSample struct {
	ResetsAt  string `json:"resets_at"`
	FlipTS    string `json:"flip_ts"`
	OutTokens int64  `json:"out_tokens"`
	// Counting names how OutTokens was counted. Samples written before
	// 2026-11-05 summed every streamed line of a message (about 1.7x too
	// high) and carry no value here; they are not comparable with the
	// message-level count the window's consumption now uses, so they are
	// re-measured from the transcripts, never mixed in.
	Counting string `json:"counting,omitempty"`
}

// quotaCountingMessage marks a sample counted once per assistant message.
const quotaCountingMessage = "message"

func quotaSamplesPath() string {
	return filepath.Join(stateDir(), "quota_samples.jsonl")
}

// maxQuotaSamples bounds the cache file (it was append-only and grew
// forever). Plenty for a stable empirical estimate; newest windows
// win on overflow.
const maxQuotaSamples = 50

// estimateQuota measures any not-yet-cached overage-flip windows
// (bounded to the most recent maxQuotaSamples) and returns the
// empirical estimate. Each window's sample is commandem-observed output tokens in
// [Start, FlipTS] across all registered projects - a conservative
// lower bound on the true ceiling. The cache is keyed by window, so a
// window is measured exactly ONCE; an uncached batch is computed in a
// single transcript pass per project (claude.AggregateRanges), not
// one full re-parse per window.
func estimateQuota(configs []registry.ProjectConfig) agents.QuotaEstimate {
	flips := agents.RateLimitFlips()
	if len(flips) > maxQuotaSamples {
		flips = flips[:maxQuotaSamples]
	}
	cached := loadQuotaSamples() // resets_at -> sample

	var ranges []claude.TimeRange
	var pending []agents.QuotaWindow
	for _, w := range flips {
		if c, ok := cached[w.ResetsAt.UTC().Format(time.RFC3339)]; ok && c.Counting == quotaCountingMessage {
			continue
		}
		ranges = append(ranges, claude.TimeRange{Since: w.Start, Until: w.FlipTS})
		pending = append(pending, w)
	}
	if len(ranges) > 0 {
		sum := make([]int64, len(ranges))
		complete := true
		for _, c := range configs {
			if outs, err := claude.AggregateRanges(c.WorkingDir, ranges); err == nil {
				for i, v := range outs {
					sum[i] += v
				}
			} else {
				complete = false
				fmt.Fprintf(os.Stderr, "commandem: quota sample incomplete for %q (%v); pending windows will be retried\n", c.Name, err)
			}
		}
		added := false
		for i, w := range pending {
			// A 0-token sample (empty/erroring registry, or a window
			// predating any local transcript) is "not yet
			// measurable", not "the ceiling was 0" — caching it would
			// crush MedianOut and make PctUsed explode. Leave it
			// uncached so it's retried next run.
			if !complete || sum[i] <= 0 {
				continue
			}
			cached[w.ResetsAt.UTC().Format(time.RFC3339)] = quotaSample{
				ResetsAt:  w.ResetsAt.UTC().Format(time.RFC3339),
				FlipTS:    w.FlipTS.UTC().Format(time.RFC3339),
				OutTokens: sum[i],
				Counting:  quotaCountingMessage,
			}
			added = true
		}
		if added {
			saveQuotaSamples(cached)
		}
	}

	outs := make([]int64, 0, len(cached))
	for _, s := range cached {
		if s.Counting != quotaCountingMessage {
			continue // legacy per-line count: re-measured above or left out
		}
		outs = append(outs, s.OutTokens)
	}
	return agents.EstimateFromSamples(outs)
}

func loadQuotaSamples() map[string]quotaSample {
	m := map[string]quotaSample{}
	raw, err := os.ReadFile(quotaSamplesPath())
	if err != nil {
		return m
	}
	for _, ln := range store.SplitLines(raw) {
		var s quotaSample
		if json.Unmarshal(ln, &s) == nil && s.ResetsAt != "" {
			m[s.ResetsAt] = s // dedup by window; last line wins
		}
	}
	return m
}

// saveQuotaSamples rewrites the cache atomically, deduped (map) and
// bounded to the maxQuotaSamples newest windows by ResetsAt. Replaces
// the old unbounded append-only writer.
func saveQuotaSamples(m map[string]quotaSample) {
	all := make([]quotaSample, 0, len(m))
	for _, s := range m {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ResetsAt > all[j].ResetsAt })
	if len(all) > maxQuotaSamples {
		all = all[:maxQuotaSamples]
	}
	var buf []byte
	for _, s := range all {
		line, err := json.Marshal(s)
		if err != nil {
			continue
		}
		buf = append(buf, line...)
		buf = append(buf, '\n')
	}
	_ = store.WriteAtomic(quotaSamplesPath(), buf, 0o644) // best-effort prune; stale samples are harmless
}

// cmdUsage aggregates Claude usage across EVERY registered project -
// the closest obtainable thing to "total current usage." (Anthropic
// exposes no subscription-quota/headroom API; this is consumption, not
// remaining allowance.) Read-only; reuses claude.Aggregate.
// maybeAutoRefreshUsage keeps the exact rate-limit % from going stale WITHOUT a
// human running a terminal claude session: when the pref is on and the cached %
// is older than usageRefreshStale, it spawns ONE detached `usage --refresh`
// (the Haiku probe) in the background and returns immediately. A cooldown stamp
// makes the app's frequent `usage --json` polling safe -- at most one probe per
// usageRefreshCooldown, and only while stale (once fresh, it stops). Every guard
// fails toward NOT spawning, so a broken pref/clock never spawns a turn loop.
const (
	usageRefreshStale    = 90 * time.Minute
	usageRefreshCooldown = 45 * time.Minute
)

// usageRefreshEvery resolves the effective staleness window from the
// usage_refresh_interval pref, defaulting to usageRefreshStale. The cooldown
// is half the interval so a due refresh is never blocked by its predecessor,
// with a 60s floor so a mistyped "1s" cannot become a spend loop.
func usageRefreshEvery(pref string) (stale, cooldown time.Duration) {
	stale = usageRefreshStale
	if d, err := time.ParseDuration(strings.TrimSpace(pref)); err == nil && d > 0 {
		stale = d
	}
	if stale < time.Minute {
		stale = time.Minute
	}
	cooldown = stale / 2
	if cooldown < 30*time.Second {
		cooldown = 30 * time.Second
	}
	return stale, cooldown
}

// shouldAutoRefreshUsage is the pure decision (testable without spawning): spawn
// only when enabled, the cached capture is missing/older than usageRefreshStale,
// AND the last attempt is missing/older than usageRefreshCooldown. Every parse
// failure falls through to the permissive branch EXCEPT enabled, so a bad clock
// never blocks a legitimately-due refresh -- but a fresh capture or a recent
// attempt always suppresses it.
func shouldAutoRefreshUsage(enabled bool, capturedAt, lastAttempt string, now time.Time) bool {
	return shouldAutoRefreshUsageEvery(enabled, capturedAt, lastAttempt, now, usageRefreshStale, usageRefreshCooldown)
}

// shouldAutoRefreshUsageEvery is the interval-parameterized core.
func shouldAutoRefreshUsageEvery(enabled bool, capturedAt, lastAttempt string, now time.Time, stale, cooldown time.Duration) bool {
	if !enabled {
		return false
	}
	if capturedAt != "" {
		if t, e := time.Parse(time.RFC3339, capturedAt); e == nil && now.Sub(t) < stale {
			return false
		}
	}
	if lastAttempt != "" {
		if t, e := time.Parse(time.RFC3339, lastAttempt); e == nil && now.Sub(t) < cooldown {
			return false
		}
	}
	return true
}

func usageRefreshAttemptPath(account string) string {
	if strings.TrimSpace(account) == "" || strings.EqualFold(account, agentaccount.DefaultName) {
		return support.Path("usage_refresh_attempt")
	}
	return filepath.Join(filepath.Dir(agents.ClaudeRealUsagePath(account)), "refresh_attempt")
}

type claudeUsageTarget struct {
	Account string
	Home    string
	Managed bool
}

// resolveClaudeUsageTarget binds refresh evidence to the identity that will
// actually pay for the probe. An omitted flag inherits CLAUDE_CONFIG_DIR; if
// that root belongs to a registered Profile, use its name. An unregistered
// inherited root stays explicitly unknown and cannot populate a Profile cache.
func resolveClaudeUsageTarget(requested string) (claudeUsageTarget, error) {
	requested = strings.TrimSpace(requested)
	profile, err := agentaccount.Resolve("claude", requested)
	if err != nil {
		return claudeUsageTarget{}, err
	}
	target := claudeUsageTarget{
		Account: profile.Name,
		Home:    profile.RuntimeHome("claude"),
		Managed: true,
	}
	// A non-default named Profile has its own managed home and safely
	// overrides the inherited environment. "default" is different: by
	// contract it preserves CLAUDE_CONFIG_DIR, so resolve that environment
	// before attributing or caching its quota evidence.
	if requested != "" && !strings.EqualFold(profile.Name, agentaccount.DefaultName) {
		return target, nil
	}
	if name, ok := envSelectedAccount("claude", target.Home); ok {
		if name == accountSourceEnv {
			target.Account = ""
			target.Managed = false
			return target, nil
		}
		managed, err := agentaccount.Resolve("claude", name)
		if err != nil {
			return claudeUsageTarget{}, err
		}
		target.Account = managed.Name
		target.Home = managed.RuntimeHome("claude")
	}
	return target, nil
}

func cmdUsage(cmd *cobra.Command, _ []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	analysis, _ := cmd.Flags().GetBool("analysis")
	refresh, _ := cmd.Flags().GetBool("refresh")

	fleet, _ := cmd.Flags().GetBool("fleet")
	if cached, _ := cmd.Flags().GetBool("cached"); cached && !fleet {
		fmt.Fprintln(os.Stderr, "commandem: --cached applies only with --fleet")
		return 2
	}
	if fleet {
		if refresh || analysis || cmd.Flags().Changed("agent") {
			fmt.Fprintln(os.Stderr, "commandem: --fleet cannot be combined with --agent, --refresh or --analysis")
			return 2
		}
		usagefleet.TokenCacheRefresh, _ = cmd.Flags().GetBool("refresh-estimate")
		now := time.Now()
		var report fleetUsageReport
		if cached, _ := cmd.Flags().GetBool("cached"); cached {
			if usagefleet.TokenCacheRefresh {
				fmt.Fprintln(os.Stderr, "commandem: --cached reads caches only and cannot be combined with --refresh-estimate")
				return 2
			}
			report = readFleetUsageNoProbe(now)
		} else {
			report = readFleetUsageContext(cmd.Context(), now)
		}
		chats, lanesStatus, sourceCoverage := readFleetChatsOnAccountsWithCoverage(now)
		lanes := foldLanesAtLimit(report.Rows, chats)
		report.LanesAtLimit, report.LanesAtLimitStatus = &lanes, lanesStatus
		report.LanesAtLimitCoverage = fleetLanesAtLimitCoverage(report.Rows, chats, sourceCoverage, now)
		report.SameAccount = fleetSameAccount()
		if jsonOut {
			return emitJSON(fleetUsageWire(cmd.Context(), report))
		}
		printFleetUsage(report, now)
		return 0
	}

	agent, _ := cmd.Flags().GetString("agent")
	if agent == "codex" {
		accountName, _ := cmd.Flags().GetString("account")
		account, accountErr := agentaccount.Resolve("codex", accountName)
		if accountErr != nil {
			fmt.Fprintln(os.Stderr, "commandem:", accountErr)
			return 1
		}
		if analysis || refresh {
			fmt.Fprintln(os.Stderr, "commandem: --analysis and --refresh are Claude-only; Codex quota reads are always fresh and spend no model turn")
			return 1
		}
		report, err := agents.ReadCodexQuotaAt(cmd.Context(), account.RuntimeHome("codex"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		report.Account = account.Name
		if jsonOut {
			_ = json.NewEncoder(os.Stdout).Encode(report)
		} else {
			b, _ := json.MarshalIndent(report, "", "  ")
			fmt.Println(string(b))
		}
		return 0
	}
	if agent != "" && agent != "claude" {
		fmt.Fprintln(os.Stderr, "commandem: usage --agent must be claude or codex")
		return 1
	}
	// Claude keeps ONE statusline cache per Profile, so the subscription
	// meter is per-identity too: a Max account and a work account do not
	// share a window. Resolving the Profile here is what makes "whose quota
	// paid for this" answerable for claude, not only codex.
	accountName, _ := cmd.Flags().GetString("account")
	usageTarget, err := resolveClaudeUsageTarget(accountName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	if refresh && !usageTarget.Managed {
		fmt.Fprintln(os.Stderr, "commandem: CLAUDE_CONFIG_DIR selects an unregistered Claude home; choose a registered account with --account before refreshing quota")
		return 2
	}
	claudeAccount := usageTarget.Account
	claudeAccountHome := usageTarget.Home

	// --refresh harvests the EXACT usage % first. Current Claude versions emit
	// unifiedWindows headlessly; an older CLI falls back to the statusLine PTY
	// probe. Both spend one tiny turn and run inside the selected Profile.
	// Failure is non-fatal -- the report still renders cached evidence below.
	if refresh {
		if !jsonOut {
			fmt.Fprintln(os.Stderr,
				"commandem: harvesting exact usage (one minimal headless Haiku turn; older Claude builds may require a second PTY turn)...")
		}
		// Headless FIRST: one minimal haiku turn (measured 3 in / 4 out tokens,
		// $0.00057 warm) now carries unifiedWindows, so the PTY probe is the
		// fallback for a claude too old to emit it rather than the default.
		if err := agents.HarvestRealUsageForAccount(context.Background(), 45*time.Second,
			claudeAccount, claudeAccountHome); err == nil {
			if u := loadClaudeRealUsageForAccount(claudeAccount); u != nil && !jsonOut {
				fmt.Fprintf(os.Stderr, "commandem: harvested exact usage (%s)\n", harvestedUsageSummary(u))
			}
		} else if u, err := refreshClaudeUsageForAccount(45*time.Second, claudeAccount, claudeAccountHome); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: usage refresh failed: %v\n", err)
		} else if !jsonOut {
			fmt.Fprintf(os.Stderr, "commandem: harvested exact usage (%s)\n", harvestedUsageSummary(u))
		}
	} else {
		// Opportunistic auto-refresh (opt-in pref): when the exact % is stale,
		// spawn ONE detached Haiku probe in the background so the NEXT read is
		// fresh. Bounded by a cooldown so the app's frequent polling can't
		// hammer it. Off unless usage_auto_refresh is set.
		if usageTarget.Managed {
			maybeAutoRefreshUsage(claudeAccount)
		}
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	var rep usageReport

	// Current rolling window from claude's own telemetry (phase 1's
	// persisted resets_at). When known, the same single pass that
	// computes all-time also sums consumption since the window start.
	win, haveWin := agents.RateWindow{}, false
	if claudeAccount == agentaccount.DefaultName {
		win, haveWin = agents.LatestWindow()
	}
	since := time.Time{}
	if haveWin {
		since = win.Start
		rep.Window = &windowReport{
			Type: win.Type, Status: win.Status, Overage: win.Overage,
			ResetsAt: win.ResetsAt.UTC().Format(time.RFC3339),
			Stale:    win.Stale,
		}
	}

	// BOTH windows as traffic lights (5h + 7d), the live headless signal.
	// Sorted so the session (five_hour) precedes the weekly (seven_day).
	latestWindows := map[string]agents.RateWindow{}
	if claudeAccount == agentaccount.DefaultName {
		latestWindows = agents.LatestWindows()
	}
	for _, t := range []string{"five_hour", "seven_day"} {
		if w, ok := latestWindows[t]; ok {
			rep.Windows = append(rep.Windows, windowLight{
				Type: w.Type, Status: w.Status, Overage: w.Overage,
				ResetsAt: w.ResetsAt.UTC().Format(time.RFC3339),
				Stale:    w.Stale,
			})
		}
	}

	// Parse each project's transcripts CONCURRENTLY (bounded) -- the per-file
	// content cache makes the parse itself cheaper, and fan-out overlaps the N
	// projects instead of reading them one at a time. Merge serially after.
	type ures struct {
		name  string
		st, w claude.Stats
		err   error
	}
	ur := make([]ures, len(configs))
	var g errgroup.Group
	g.SetLimit(sources.FanoutLimit)
	for i, c := range configs {
		i, c := i, c
		g.Go(func() error {
			st, w, aerr := claude.AggregateWithWindowAt(claudeAccountHome, c.WorkingDir, since)
			ur[i] = ures{name: c.Name, st: st, w: w, err: aerr}
			return nil
		})
	}
	_ = g.Wait()
	for _, r := range ur {
		if r.err != nil {
			// Don't trust a partial parse -- but don't drop the project
			// silently either: a scan failure (e.g. an over-long transcript
			// line) would otherwise vanish from the totals with zero signal.
			fmt.Fprintf(os.Stderr,
				"commandem: warning: skipped %q usage (%v)\n", r.name, r.err)
			rep.TotalsPartial = true
			rep.Projects = append(rep.Projects, usageRow{Name: r.name, Error: "transcript usage unavailable: " + r.err.Error()})
			continue
		}
		rep.Total.Sessions += r.st.Sessions
		rep.Total.UserMessages += r.st.UserMessages
		rep.Total.AssistantMessages += r.st.AssistantMessages
		rep.Total.InputTokens += r.st.InputTokens
		rep.Total.OutputTokens += r.st.OutputTokens
		if rep.Window != nil {
			rep.Window.Consumed.Sessions += r.w.Sessions
			rep.Window.Consumed.UserMessages += r.w.UserMessages
			rep.Window.Consumed.AssistantMessages += r.w.AssistantMessages
			rep.Window.Consumed.InputTokens += r.w.InputTokens
			rep.Window.Consumed.OutputTokens += r.w.OutputTokens
		}
		rep.Projects = append(rep.Projects, usageRow{Name: r.name, Stats: r.st})
	}
	// Empirical headroom estimate (phase 3) - only when there's a
	// current window AND at least one overage-flip was ever observed.
	if rep.Window != nil && claudeAccount == agentaccount.DefaultName {
		if est := estimateQuota(configs); est.Samples > 0 {
			rep.Window.Estimate = &est
			if est.MedianOut > 0 {
				p := int(rep.Window.Consumed.OutputTokens * 100 / est.MedianOut)
				if p < 0 {
					p = 0
				}
				if p > 999 {
					p = 999
				}
				rep.Window.PctUsed = p
			}
		}
	}

	// Ground-truth subscription usage (the REAL Claude /usage numbers),
	// harvested by `commandem statusline` if installed. Preferred over the
	// estimate above.
	if usageTarget.Managed {
		rep.Real = loadClaudeRealUsageForAccount(claudeAccount)
	} else {
		rep.AccountState = "unmanaged_environment"
	}
	if usageTarget.Managed && claudeAccount != agentaccount.DefaultName {
		rep.Account = claudeAccount
	}

	// Weekly activity analysis from claude's own stats-cache.json (the data
	// behind its in-app /usage). Always attached for --json; printed in text
	// mode only with --analysis. A missing cache is silent; a real read
	// error is surfaced but non-fatal.
	if sc, scErr := claude.LoadStatsCacheAt(claudeAccountHome); scErr != nil {
		rep.ActivityError = "Claude activity unavailable: " + scErr.Error()
		fmt.Fprintf(os.Stderr, "commandem: warning: could not read claude stats-cache (%v)\n", scErr)
	} else {
		rep.Activity = buildActivityReport(sc)
	}

	// GROUND-TRUTH org API usage, when a Console admin credential exists.
	// A network call, so it runs only when opted in -- Available() is false
	// for every subscription-only account and the whole path is skipped.
	rep.Org = fetchOrgUsage(7)

	// Busiest first (by output tokens - the work the agent produced).
	sort.Slice(rep.Projects, func(i, j int) bool {
		return rep.Projects[i].OutputTokens > rep.Projects[j].OutputTokens
	})

	if jsonOut {
		if code := emitJSON(rep); code != 0 {
			return code
		}
		if rep.TotalsPartial || rep.ActivityError != "" {
			return 1
		}
		return 0
	}
	if o := rep.Org; o != nil {
		fmt.Println()
		fmt.Println("  Organization API usage (ground truth, last 7d)")
		if o.Err != "" {
			// Never let a failed fetch read as "you spent nothing".
			fmt.Printf("    unavailable: %s\n", o.Err)
		} else {
			total := o.UncachedInput + o.CachedInput + o.CacheCreation + o.Output
			fmt.Printf("    tokens            %s (input %s, cache read %s, output %s)\n",
				humanCount(total), humanCount(o.UncachedInput),
				humanCount(o.CachedInput), humanCount(o.Output))
			if o.CostUSD != nil {
				fmt.Printf("    cost              $%.2f (billed, not an estimate)\n", *o.CostUSD)
			}
			for _, m := range sortedModelKeys(o.PerModel) {
				fmt.Printf("      %-18s %s\n", m, humanCount(o.PerModel[m]))
			}
			if total == 0 {
				// The expected result for a subscription user who set up an
				// org: correct, and confusing unless it says so.
				fmt.Println("    (no API traffic billed to this organization -- a Pro/Max")
				fmt.Println("     subscription is a separate meter and is not reported here)")
			}
		}
		fmt.Println()
	}
	if rep.AccountState == "unmanaged_environment" {
		fmt.Println("  Claude subscription unavailable: CLAUDE_CONFIG_DIR is not a registered Profile")
		fmt.Println("    choose a registered Profile to read or refresh exact quota evidence")
		fmt.Println()
	}
	if r := rep.Real; r != nil {
		// Disclose the capture age: the harvest is a snapshot from the last
		// `commandem statusline` render, not a live read, and only windows that
		// have NOT reset since capture survive loadClaudeRealUsage's filter.
		age := ""
		if t, e := time.Parse(time.RFC3339, r.CapturedAt); e == nil {
			d := time.Since(t)
			switch {
			case d < time.Hour:
				age = fmt.Sprintf(", %dm ago", int(d.Minutes()))
			case d < 24*time.Hour:
				age = fmt.Sprintf(", %dh ago", int(d.Hours()))
			default:
				age = fmt.Sprintf(", %dd ago", int(d.Hours())/24)
			}
		}
		fmt.Printf("  Claude subscription (from /usage%s)\n", age)
		if w := r.FiveHour; w != nil {
			fmt.Printf("    5-hour window       %.0f%% used\n", w.UsedPercentage)
		}
		if w := r.SevenDay; w != nil {
			fmt.Printf("    7-day window        %.0f%% used\n", w.UsedPercentage)
		}
		if w := r.SevenDayOpus; w != nil {
			fmt.Printf("    7-day Opus          %.0f%% used\n", w.UsedPercentage)
		}
		fmt.Println()
	}
	// The live traffic light (headless-available: status + reset per window).
	// This is what commandem can ALWAYS show from its own chat/agent runs, even
	// with no interactive terminal -- the exact percentages above appear only
	// when `commandem statusline` is installed and a terminal session refreshes.
	if len(rep.Windows) > 0 {
		fmt.Println("  Claude limits (live telemetry)")
		for _, w := range rep.Windows {
			fmt.Printf("    %-16s %s\n", windowLabel(w.Type)+":", trafficLine(w))
		}
		if rep.Real == nil {
			fmt.Println("    exact %             needs an interactive terminal + `commandem statusline`")
		}
		fmt.Println()
	}
	t := rep.Total
	fmt.Printf("Claude usage across %d projects\n\n", len(rep.Projects))
	if rep.TotalsPartial {
		fmt.Println("  Total (partial; unavailable projects excluded)")
	} else {
		fmt.Println("  Total")
	}
	fmt.Printf("    sessions            %d\n", t.Sessions)
	fmt.Printf("    your messages       %s\n", commifyInt64(int64(t.UserMessages)))
	fmt.Printf("    agent messages      %s\n", commifyInt64(int64(t.AssistantMessages)))
	fmt.Printf("    input tokens        %s\n", commifyInt64(t.InputTokens))
	fmt.Printf("    output tokens       %s\n", commifyInt64(t.OutputTokens))
	fmt.Println()
	if w := rep.Window; w != nil {
		c := w.Consumed
		hdr := fmt.Sprintf("Current %s window", w.Type)
		if w.Stale {
			hdr = fmt.Sprintf("Last %s window (rolled - run a chat to refresh)", w.Type)
		}
		fmt.Printf("  %s\n", hdr)
		if reset, perr := time.Parse(time.RFC3339, w.ResetsAt); perr == nil {
			fmt.Printf("    resets              %s\n",
				reset.Local().Format("Mon 3:04 PM"))
		}
		if w.Overage {
			fmt.Println("    overage             YES (included allowance spent)")
		}
		fmt.Printf("    your messages       %s\n", commifyInt64(int64(c.UserMessages)))
		fmt.Printf("    agent messages      %s\n", commifyInt64(int64(c.AssistantMessages)))
		fmt.Printf("    input tokens        %s\n", commifyInt64(c.InputTokens))
		fmt.Printf("    output tokens       %s\n", commifyInt64(c.OutputTokens))
		if e := w.Estimate; e != nil {
			wsfx := "s"
			if e.Samples == 1 {
				wsfx = ""
			}
			fmt.Printf("    est. headroom       ~ >=%d%% used  (median limit-hit ~%s out-tok over %d window%s; range %s-%s)\n",
				w.PctUsed, commifyInt64(e.MedianOut), e.Samples,
				wsfx, commifyInt64(e.MinOut), commifyInt64(e.MaxOut))
		} else {
			fmt.Println("    est. headroom       unknown (no observed limit-hit yet)")
		}
		fmt.Println("    (polaris-observed proxy; claude.ai / other CLI not counted - that page is ground truth)")
		fmt.Println()
	}
	for _, p := range rep.Projects {
		if p.Error != "" {
			fmt.Printf("  %s: %s\n", p.Name, p.Error)
			continue
		}
		if p.Sessions == 0 {
			continue
		}
		fmt.Printf("  %-26s %4d sess | you %s / agent %s | out %s tok\n",
			p.Name, p.Sessions,
			commifyInt64(int64(p.UserMessages)),
			commifyInt64(int64(p.AssistantMessages)),
			commifyInt64(p.OutputTokens))
	}

	if analysis && rep.ActivityError != "" {
		fmt.Printf("\n  %s\n", rep.ActivityError)
	} else if analysis {
		printActivityAnalysis(rep.Activity)
	} else if rep.Activity != nil {
		fmt.Println("\n  (run `commandem usage --analysis` for the weekly claude activity breakdown)")
	}
	if rep.TotalsPartial || rep.ActivityError != "" {
		return 1
	}
	return 0
}

// printActivityAnalysis renders the weekly-usage-with-analysis section
// (the claude /usage equivalent) from the stats cache.
func printActivityAnalysis(a *activityReport) {
	if a == nil {
		fmt.Println("\n  Claude activity analysis: no stats-cache.json found (run claude interactively once).")
		return
	}
	fmt.Printf("\n  Claude activity analysis (from stats-cache, as of %s)\n", a.AsOf)

	if len(a.RecentDays) > 0 {
		fmt.Println("    Recent days")
		for _, d := range a.RecentDays {
			label := d.Date
			if t, err := time.Parse("2006-01-02", d.Date); err == nil {
				label = t.Format("Mon 01-02")
			}
			fmt.Printf("      %-10s %5s msg  %3d sess  %5s tools\n",
				label, commifyInt64(int64(d.MessageCount)), d.SessionCount,
				commifyInt64(int64(d.ToolCallCount)))
		}
		w := a.Week
		trend := ""
		if a.PriorWeek.Messages > 0 {
			delta := (a.Week.Messages - a.PriorWeek.Messages) * 100 / a.PriorWeek.Messages
			sign := "+"
			if delta < 0 {
				sign = ""
			}
			trend = fmt.Sprintf("  (vs prior %dd: %s%d%% msgs)", a.PriorWeek.Days, sign, delta)
		}
		fmt.Printf("      %-10s %5s msg  %3d sess  %5s tools%s\n",
			fmt.Sprintf("%dd total", w.Days), commifyInt64(int64(w.Messages)),
			w.Sessions, commifyInt64(int64(w.Tools)), trend)
	}

	if len(a.Models) > 0 {
		fmt.Println("    By model (lifetime)")
		for _, m := range a.Models {
			fmt.Printf("      %-26s out %6s | in %6s | cache-read %7s\n",
				shorten(m.Model, 26),
				humanCount(m.Usage.OutputTokens), humanCount(m.Usage.InputTokens),
				humanCount(m.Usage.CacheReadInputTokens))
		}
	}

	fmt.Println("    Patterns")
	if a.BusiestHour >= 0 {
		fmt.Printf("      busiest hour     %02d:00\n", a.BusiestHour)
	}
	if a.BusiestWeekday != "" {
		fmt.Printf("      busiest weekday  %s\n", a.BusiestWeekday)
	}
	since := a.Since
	if since == "" {
		since = "unknown"
	}
	fmt.Printf("      lifetime         %s sessions, %s messages since %s\n",
		commifyInt64(int64(a.LifetimeSess)), commifyInt64(int64(a.LifetimeMsgs)), since)
}

// humanCount renders a token count compactly (1.2K, 3.4M, 5.6B) for the
// dense per-model table; the precise values stay in --json.
func humanCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return commifyInt64(n)
	}
}

// sortedModelKeys gives the per-model breakdown a stable, biggest-first order.
func sortedModelKeys(m map[string]int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
	return keys
}
