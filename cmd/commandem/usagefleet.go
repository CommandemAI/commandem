package main

// Fleet never launches a model turn or usage probe. Claude and Gemini rows use
// already-local evidence; Codex rows use its read-only account quota RPC.
// Missing evidence is null, never zero headroom.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
)

type fleetUsageRow struct {
	Provider   string   `json:"provider"`
	Account    string   `json:"account,omitempty"`
	Kind       string   `json:"kind"`
	Window     string   `json:"window"`
	Evidence   string   `json:"evidence,omitempty"`
	UsedPct    *float64 `json:"used_pct"`
	AmountUSD  *float64 `json:"amount_usd"`
	ResetsAt   string   `json:"resets_at,omitempty"`
	AsOf       string   `json:"as_of,omitempty"`
	Freshness  *int64   `json:"freshness"`
	Source     string   `json:"source"`
	ConsoleURL string   `json:"console_url,omitempty"`
	// LimitState is the one place the near/at thresholds live, so no shell
	// re-derives them. A row with no percentage is unknown, never ok.
	LimitState string `json:"limit_state"`
	// CacheState is set only by the no-probe read (`--cached`): whether this
	// account's cached evidence is fresh, stale or absent.
	CacheState string `json:"cache_state,omitempty"`
}

// Wire vocabulary pinned in contract/vocab.json (usage_limit_states,
// usage_cache_states) and asserted on both sides.
const (
	fleetLimitOK      = "ok"
	fleetLimitNear    = "near"
	fleetLimitAt      = "at"
	fleetLimitUnknown = "unknown"

	fleetCacheFresh = "fresh"
	fleetCacheStale = "stale"
	fleetCacheEmpty = "empty"

	// Passive account/lane JOIN coverage is distinct from quota cache age.
	// Pinned to usage_lane_coverage_states in contract/vocab.json.
	fleetLaneCoverageAvailable = chatlanes.SourceAvailable
	fleetLaneCoverageMissing   = chatlanes.SourceMissing
	fleetLaneCoverageInvalid   = chatlanes.SourceInvalid
	fleetLaneCoveragePartial   = "partial"
	fleetLaneCoverageStale     = "stale"

	fleetLimitNearPct = 90.0
	fleetLimitAtPct   = 95.0
	// fleetCacheStaleAfter is when cached account evidence stops being shown as
	// current. Claude evidence is captured per turn, so an idle account goes
	// stale; the number is kept and labelled, never dropped.
	fleetCacheStaleAfter = 15 * time.Minute
)

func fleetLimitState(r fleetUsageRow) string {
	switch {
	case r.UsedPct == nil:
		return fleetLimitUnknown
	case *r.UsedPct >= fleetLimitAtPct:
		return fleetLimitAt
	case *r.UsedPct >= fleetLimitNearPct:
		return fleetLimitNear
	}
	return fleetLimitOK
}

// fleetUsageCacheInfo labels a no-probe report as a whole, so an empty or stale
// cache can never be read as "nothing is in use".
type fleetUsageCacheInfo struct {
	State             string `json:"state"`
	AsOf              string `json:"as_of,omitempty"`
	StaleAfterSeconds int64  `json:"stale_after_seconds"`
	Detail            string `json:"detail"`
}

const (
	fleetEvidenceReported      = "reported"
	fleetEvidenceObserved      = "observed"
	fleetEvidenceEstimated     = "estimated"
	fleetEvidenceUnreported    = "unreported"
	fleetEvidenceUnavailable   = "unavailable"
	fleetEvidenceNotApplicable = "not_applicable"
)

type fleetClaudeAccount struct {
	Name    string
	Usage   *claudeRealUsage
	Written time.Time
	// Shape is the account-bound window-shape evidence (agents.LoadWindowShape).
	// The zero value says nothing, so a row keeps today's "unreported".
	Shape agents.WindowShape
}
type fleetCodexAccount struct {
	Name   string
	Report *agents.CodexQuotaReport
	Source string
	// Home is the concrete Codex home Report was read from (or, for a row with
	// no report, the home this account is bound to). It is stored beside the
	// cached figure so a row labelled with one account can never silently show
	// another account's quota.
	Home string
}
type fleetGeminiAccount struct {
	Name    string
	Source  string
	LimitAt time.Time
}

// fleetAntigravityAccount is one Antigravity account's own step-log activity
// (internal/tokens.AntigravityUsage). Antigravity reports no quota, so this is
// activity text on an "unreported" row, never a percentage.
type fleetAntigravityAccount struct {
	Name    string
	Summary tokens.AntigravitySummary
	// Limit is the account's recorded quota error (agents.AntigravityLimits).
	// It only matters while its reset is in the future.
	Limit *agents.AntigravityLimit
}

func fleetAntigravityRow(a fleetAntigravityAccount, now time.Time) fleetUsageRow {
	const noQuota = "quota percentage and reset are not reported by Antigravity"
	src := ""
	if a.Summary.Evidence == "observed" {
		src = fmt.Sprintf("today: %d model steps in %d conversations, %s input, %s cached, %s output tokens (read from Antigravity's own step log)",
			a.Summary.Steps, a.Summary.Conversations, fleetGroup(a.Summary.InputTokens), fleetGroup(a.Summary.CacheReadTokens), fleetGroup(a.Summary.OutputTokens))
	} else {
		src = a.Summary.Gap
		if src == "" {
			src = "activity unavailable"
		}
	}
	if a.Summary.Evidence == "observed" && a.Summary.Gap != "" {
		src += "; " + a.Summary.Gap
	}
	// A recorded quota error whose reset is still ahead is the one thing
	// Antigravity does report. Past the reset the record is ignored.
	if a.Limit != nil {
		if reset, err := time.Parse(time.RFC3339, a.Limit.ResetsAt); err == nil && reset.After(now) {
			return fleetUsageRow{Provider: "antigravity", Account: a.Name, Kind: "subscription", Window: "plan",
				Evidence: fleetEvidenceReported, ResetsAt: fleetStamp(reset), AsOf: a.Limit.LimitedAt,
				Source: "Antigravity reported 'quota reached'; resets " + reset.Local().Format("Mon Jan 2 3:04 PM")}
		}
	}
	return fleetUsageRow{Provider: "antigravity", Account: a.Name, Kind: "subscription", Window: "plan",
		Evidence: fleetEvidenceUnreported, Source: src + "; " + noQuota}
}

// fleetGroup writes n with comma thousands separators.
func fleetGroup(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

type fleetUsageReport struct {
	Demotions      int             `json:"demotions"`
	Escalations    int             `json:"escalations"`
	DelegatedEdits *int            `json:"delegated_edits,omitempty"`
	ByRole         []roleSpend     `json:"by_role,omitempty"`
	SchemaVersion  int             `json:"schema_version"`
	Rows           []fleetUsageRow `json:"rows"`
	// Cache is present only on the no-probe read (`usage --fleet --cached`).
	Cache *fleetUsageCacheInfo `json:"cache,omitempty"`
	// LanesAtLimit is set by the usage verb only: which accounts at their limit
	// have chats on them. A pointer so "none" is an empty list, not an absent key.
	LanesAtLimit       *[]fleetLanesAtLimit `json:"lanes_at_limit,omitempty"`
	LanesAtLimitStatus string               `json:"lanes_at_limit_status,omitempty"`
	// Source readability above keeps its frozen meaning. Coverage separately
	// qualifies the freshness/completeness of the passive account/quota JOIN.
	LanesAtLimitCoverage string `json:"lanes_at_limit_coverage,omitempty"`
	// SameAccount (additive) lists named accounts of one provider that are
	// signed in as the same account (hash comparison of a non-secret identifier,
	// never a token). Absent when there is no duplicate or no identifier.
	SameAccount []agentaccount.SameAccountGroup `json:"same_account,omitempty"`
}

// fleetSameAccount compares the non-secret account fingerprints of every named
// account, per provider that has one (Codex, Claude), and returns the groups of
// two or more signed in as the same account. Unknown never groups; an unreadable
// provider is skipped. It reads auth/config files in memory only.
func fleetSameAccount() []agentaccount.SameAccountGroup {
	var out []agentaccount.SameAccountGroup
	for _, agent := range []string{"claude", "codex"} {
		groups, err := agentaccount.SameAccountGroups(agent)
		if err != nil {
			continue
		}
		out = append(out, groups...)
	}
	return out
}

// fleetLanesAtLimit answers "which chats sit on an account that cannot act"
// (the 2026-10-30 silent lane). Tabs counts running chats from the lane ledger
// plus open tabs that have not started, each once.
type fleetLanesAtLimit struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Tabs     int    `json:"tabs"`
}

type fleetChatOnAccount struct{ Provider, Account, Key string }

// foldLanesAtLimit joins chats to the accounts whose rows are at their limit.
// A chat with no recorded account is unknown and is not counted.
func foldLanesAtLimit(rows []fleetUsageRow, chats []fleetChatOnAccount) []fleetLanesAtLimit {
	limited := map[string]bool{}
	for _, r := range rows {
		if r.Kind == "subscription" && r.Account != "" && r.LimitState == fleetLimitAt {
			limited[r.Provider+"\x00"+r.Account] = true
		}
	}
	seen := map[string]map[string]bool{}
	for _, c := range chats {
		id := c.Provider + "\x00" + c.Account
		if c.Account == "" || c.Key == "" || !limited[id] {
			continue
		}
		if seen[id] == nil {
			seen[id] = map[string]bool{}
		}
		seen[id][c.Key] = true
	}
	out := []fleetLanesAtLimit{}
	for id, keys := range seen {
		provider, account, _ := strings.Cut(id, "\x00")
		out = append(out, fleetLanesAtLimit{Provider: provider, Account: account, Tabs: len(keys)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Account < out[j].Account
	})
	return out
}

// readFleetChatsOnAccounts reads the two passive chat reports. Neither proves a
// chat is alive; the count is what the app last recorded.
func readFleetChatsOnAccounts(now time.Time) ([]fleetChatOnAccount, string) {
	chats, sourceStatus, _ := readFleetChatsOnAccountsWithCoverage(now)
	return chats, sourceStatus
}

// Return source readability separately from JOIN qualification. A readable old
// ledger remains available even when accounts, mounts, or quota are incomplete.
func readFleetChatsOnAccountsWithCoverage(now time.Time) ([]fleetChatOnAccount, string, string) {
	chats := []fleetChatOnAccount{}
	ledgerPath := support.InspectionPath("chat_processes.json")
	snapshot, err := chatlanes.Read(ledgerPath)
	status := snapshot.SourceStatus
	if err != nil {
		status = fleetLaneCoverageInvalid
	}
	sourceStatus := status
	if status == fleetLaneCoverageAvailable && len(snapshot.Warnings) > 0 {
		status = fleetLaneCoveragePartial
	}
	if info, e := os.Lstat(ledgerPath); e != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < 0 || now.Sub(info.ModTime()) > chatlanes.OpenPresenceMaxAge {
		if status == fleetLaneCoverageAvailable {
			status = fleetLaneCoverageStale
		}
	}
	for _, lane := range snapshot.Lanes {
		if lane.Agent == nil || lane.Account == nil || *lane.Agent == "" || *lane.Account == "" {
			if status == fleetLaneCoverageAvailable {
				status = fleetLaneCoveragePartial
			}
			continue
		}
		key := ""
		switch {
		case lane.PreferenceKey != nil && *lane.PreferenceKey != "":
			key = *lane.PreferenceKey
		case lane.PID != nil:
			key = fmt.Sprintf("pid:%d", *lane.PID)
		}
		if key == "" {
			if status == fleetLaneCoverageAvailable {
				status = fleetLaneCoveragePartial
			}
			continue
		}
		chats = append(chats, fleetChatOnAccount{Provider: *lane.Agent, Account: *lane.Account, Key: key})
	}
	openPath := support.InspectionPath("chat_open_tabs")
	open := chatlanes.ReadOpenTabs(openPath, now)
	if open.SourceStatus != fleetLaneCoverageAvailable || len(open.Warnings) > 0 {
		if status == fleetLaneCoverageAvailable {
			status = fleetLaneCoveragePartial
		}
	}
	if info, e := os.Lstat(openPath); e != nil || !info.IsDir() || now.Sub(info.ModTime()) < 0 || now.Sub(info.ModTime()) > chatlanes.OpenPresenceMaxAge {
		if status == fleetLaneCoverageAvailable {
			status = fleetLaneCoverageStale
		}
	}
	for _, tab := range open.Tabs {
		if tab.Account == "" {
			if status == fleetLaneCoverageAvailable {
				status = fleetLaneCoveragePartial
			}
			continue
		}
		chats = append(chats, fleetChatOnAccount{Provider: tab.Agent, Account: tab.Account, Key: tab.PreferenceKey})
	}
	return chats, sourceStatus, status
}

// Coverage qualifies the JOIN, not the quota threshold. Retain positive records
// even when another account/source is unknown; no incomplete report proves zero.
func fleetLanesAtLimitCoverage(rows []fleetUsageRow, chats []fleetChatOnAccount, sourceStatus string, now time.Time) string {
	if sourceStatus != fleetLaneCoverageAvailable {
		return sourceStatus
	}
	byAccount := map[string][]fleetUsageRow{}
	for _, r := range rows {
		if r.Kind == "subscription" {
			byAccount[r.Provider+"\x00"+r.Account] = append(byAccount[r.Provider+"\x00"+r.Account], r)
		}
	}
	for _, c := range chats {
		if c.Account == "" || c.Provider == "" || c.Key == "" {
			return fleetLaneCoveragePartial
		}
		quota := byAccount[c.Provider+"\x00"+c.Account]
		if len(quota) == 0 {
			return fleetLaneCoveragePartial
		}
		for _, r := range quota {
			if r.UsedPct == nil || r.LimitState == fleetLimitUnknown || r.CacheState == fleetCacheEmpty || r.CacheState == fleetCacheStale {
				return fleetLaneCoveragePartial
			}
			known := false
			if r.Freshness != nil && *r.Freshness >= 0 && *r.Freshness <= int64(fleetCacheStaleAfter/time.Second) {
				known = true
			}
			if r.AsOf != "" {
				at, e := time.Parse(time.RFC3339, r.AsOf)
				if e != nil || now.Sub(at) < 0 || now.Sub(at) > fleetCacheStaleAfter {
					return fleetLaneCoveragePartial
				}
				known = true
			}
			if !known {
				return fleetLaneCoveragePartial
			}
		}
	}
	return fleetLaneCoverageAvailable
}

type fleetUsageInputs struct {
	Now            time.Time
	ClaudeAccounts []fleetClaudeAccount
	CodexAccounts  []fleetCodexAccount
	GeminiAccounts []fleetGeminiAccount
	// AntigravityAccounts is empty on a cached read or when profiles cannot be
	// listed; the single default row then keeps its original text.
	AntigravityAccounts []fleetAntigravityAccount
	ReceiptsWritten     time.Time
	GeminiExhausted     bool
	GeminiObserved      time.Time
	Receipts            []agents.Receipt
	ReceiptsError       bool
	TokenCost           *float64
	TokenCostAt         time.Time
	// TokenCostUnavailable is non-empty when the estimate could not be shown
	// (cache older than 30 min or never computed): an explicit row says so.
	TokenCostUnavailable          string
	AnthropicAPIKey, OpenAIAPIKey bool
	AWSConfigured                 bool
}

func fleetAge(now, written time.Time) *int64 {
	if written.IsZero() {
		return nil
	}
	n := max(int64(0), int64(now.Sub(written).Seconds()))
	return &n
}
func fleetStamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func codexWindowLabel(window *agents.CodexQuotaWindow) string {
	if window == nil || window.WindowDurationMins == nil || *window.WindowDurationMins <= 0 {
		return "quota"
	}
	minutes := *window.WindowDurationMins
	if minutes%1440 == 0 {
		return fmt.Sprintf("%dd", minutes/1440)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%dh", minutes/60)
	}
	return fmt.Sprintf("%dm", minutes)
}

func foldCodexAccountUsage(account fleetCodexAccount, now time.Time) []fleetUsageRow {
	unknown := func(source string) []fleetUsageRow {
		if source == "" {
			source = "quota unavailable; check Codex sign-in"
		}
		return []fleetUsageRow{{Provider: "codex", Account: account.Name, Kind: "subscription", Window: "plan", Evidence: fleetEvidenceUnavailable, Source: source}}
	}
	if account.Report == nil {
		return unknown(account.Source)
	}
	report := account.Report
	var snapshot *agents.CodexQuotaSnapshot
	if codex, ok := report.RateLimitsByLimitID["codex"]; ok {
		snapshot = &codex
	} else if report.RateLimits != nil && (report.RateLimits.LimitID == "" || report.RateLimits.LimitID == "codex") {
		snapshot = report.RateLimits
	}
	if snapshot == nil {
		return unknown("Codex returned no subscription quota bucket")
	}
	rows := []fleetUsageRow{}
	for _, window := range []*agents.CodexQuotaWindow{snapshot.Primary, snapshot.Secondary} {
		if window == nil {
			continue
		}
		r := fleetUsageRow{
			Provider: "codex", Account: account.Name, Kind: "subscription",
			Window: codexWindowLabel(window), AsOf: fleetStamp(report.CheckedAt),
			Evidence:  fleetEvidenceReported,
			Freshness: fleetAge(now, report.CheckedAt),
			Source:    "read-only Codex account quota RPC; no model turn",
		}
		pct := window.UsedPercent
		r.UsedPct = &pct
		if window.ResetsAt != nil {
			reset := time.Unix(*window.ResetsAt, 0)
			r.ResetsAt = fleetStamp(reset)
			if !reset.After(now) {
				r.UsedPct = nil
				r.Evidence = fleetEvidenceUnavailable
				r.Source += "; reported window has reset, awaiting a fresh snapshot"
			}
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return unknown("Codex returned an empty subscription quota bucket")
	}
	return rows
}

func foldFleetUsage(in fleetUsageInputs) []fleetUsageRow {
	rows := foldFleetUsageRows(in)
	for i := range rows {
		if rows[i].LimitState == "" {
			rows[i].LimitState = fleetLimitState(rows[i])
		}
		// A reported Antigravity row has no percentage, only a limit that has
		// not lifted yet (fleetAntigravityRow), so it is at the limit.
		if rows[i].Provider == "antigravity" && rows[i].Evidence == fleetEvidenceReported {
			rows[i].LimitState = fleetLimitAt
		}
	}
	return rows
}

func foldFleetUsageRows(in fleetUsageInputs) []fleetUsageRow {
	rows := []fleetUsageRow{}
	claudeAccounts := in.ClaudeAccounts
	if len(claudeAccounts) == 0 {
		claudeAccounts = []fleetClaudeAccount{{Name: agentaccount.DefaultName}}
	}
	for _, account := range claudeAccounts {
		for _, window := range []string{"5h", "7d"} {
			r := fleetUsageRow{Provider: "claude", Account: account.Name, Kind: "subscription", Window: window, Evidence: fleetEvidenceUnreported, Source: "account usage cache; no current window captured"}
			shapeKey := agents.WindowFiveHour
			if window == "7d" {
				shapeKey = agents.WindowSevenDay
			}
			var w *claudeRealWindow
			if account.Usage != nil {
				w = account.Usage.FiveHour
				if window == "7d" {
					w = account.Usage.SevenDay
				}
			}
			// A window the account provably does not have is not "unreported":
			// it is not applicable (no percentage, no quota block). A reported
			// window always wins over the shape verdict.
			if w == nil && account.Shape.State(shapeKey) == agents.WindowNotApplicable {
				r.Evidence = fleetEvidenceNotApplicable
				r.Source = "this account has no " + window + " window: " + account.Shape.Windows[shapeKey].Reason
				rows = append(rows, r)
				continue
			}
			if account.Usage == nil {
				rows = append(rows, r)
				continue
			}
			r.AsOf = account.Usage.CapturedAt
			r.Freshness = fleetAge(in.Now, account.Written)
			if w != nil && (w.ResetsAt == 0 || w.ResetsAt > in.Now.Unix()) {
				pct := w.UsedPercentage
				r.UsedPct = &pct
				r.Evidence = fleetEvidenceReported
				r.Source = "account usage cache; live per-turn capture, not a new probe"
				if w.ResetsAt > 0 {
					r.ResetsAt = fleetStamp(time.Unix(w.ResetsAt, 0))
				}
			} else if w != nil {
				r.Evidence = fleetEvidenceUnavailable
				r.Source = "account usage cache; reported window has reset, awaiting a fresh capture"
			}
			rows = append(rows, r)
		}
	}
	codexAccounts := in.CodexAccounts
	if len(codexAccounts) == 0 {
		codexAccounts = []fleetCodexAccount{{Name: agentaccount.DefaultName, Source: "quota unavailable"}}
	}
	for _, account := range codexAccounts {
		rows = append(rows, foldCodexAccountUsage(account, in.Now)...)
	}
	requests := 0
	spend := map[string]float64{}
	observed := map[string]bool{}
	for _, r := range in.Receipts {
		if r.FinishedAt.After(in.Now) {
			continue
		}
		model := strings.ToLower(r.Model)
		if strings.Contains(model, "gemini") && r.FinishedAt.In(in.Now.Location()).Format("2006-01-02") == in.Now.Format("2006-01-02") {
			requests += r.Turns
		}
		if r.FinishedAt.Before(in.Now.AddDate(0, 0, -7)) {
			continue
		}
		provider := ""
		switch {
		case strings.Contains(model, "claude"), strings.Contains(model, "sonnet"), strings.Contains(model, "opus"), strings.Contains(model, "haiku"):
			provider = "anthropic"
		case strings.Contains(model, "gpt"), strings.Contains(model, "codex"), strings.HasPrefix(model, "o3"), strings.HasPrefix(model, "o4"):
			provider = "openai"
		}
		if provider != "" && r.CostUSD > 0 {
			spend[provider] += r.CostUSD
			observed[provider] = true
		}
	}
	geminiAccounts := in.GeminiAccounts
	if len(geminiAccounts) == 0 {
		geminiAccounts = []fleetGeminiAccount{{Name: agentaccount.DefaultName, Source: "authentication not validated"}}
	}
	for _, account := range geminiAccounts {
		g := fleetUsageRow{Provider: "gemini", Account: account.Name, Kind: "subscription", Window: "plan", Evidence: fleetEvidenceUnreported, Source: account.Source + "; quota percentage and reset are not reported by Gemini"}
		if len(geminiAccounts) == 1 {
			g.AsOf, g.Freshness = fleetStamp(in.GeminiObserved), fleetAge(in.Now, in.GeminiObserved)
			if in.ReceiptsError {
				g.Source += "; receipts unavailable; request count unknown"
			} else {
				g.Source += fmt.Sprintf("; %d requests (ours, receipt turns today; retries/unreceipted calls excluded)", requests)
			}
			if in.GeminiExhausted && !in.GeminiObserved.IsZero() {
				pct := 100.0
				g.UsedPct = &pct
				g.Evidence = fleetEvidenceObserved
				g.Source += "; observed 429 exhaustion (may be transient; no daily limit or reset reported)"
			}
		}
		if !account.LimitAt.IsZero() {
			g.LimitState, g.Evidence = fleetLimitAt, fleetEvidenceObserved
			g.AsOf, g.Freshness = fleetStamp(account.LimitAt), fleetAge(in.Now, account.LimitAt)
			g.UsedPct = nil
			g.Source = account.Source + "; Gemini reported a usage limit; quota percentage and reset are unknown"
		}
		rows = append(rows, g)
	}
	if len(geminiAccounts) > 1 {
		g := fleetUsageRow{Provider: "gemini", Kind: "activity", Window: "daily", Evidence: fleetEvidenceUnreported, AsOf: fleetStamp(in.GeminiObserved), Freshness: fleetAge(in.Now, in.GeminiObserved), Source: fmt.Sprintf("%d requests across configured profiles (ours, receipt turns today); account attribution unavailable", requests)}
		if in.ReceiptsError {
			g.Source = "receipts unavailable; aggregate request count unknown"
		}
		if in.GeminiExhausted && !in.GeminiObserved.IsZero() {
			pct := 100.0
			g.UsedPct = &pct
			g.Evidence = fleetEvidenceObserved
			g.Source += "; observed 429 exhaustion; account attribution unavailable"
		}
		rows = append(rows, g)
	}
	// These providers have no trustworthy subscription-quota feed. Keep them
	// visible so absence cannot be mistaken for an unsupported provider or a
	// zero balance. Local capacity is operator-controlled rather than a
	// subscription meter; Antigravity simply does not report quota today.
	rows = append(rows,
		fleetUsageRow{Provider: "local", Account: agentaccount.DefaultName, Kind: "capacity", Window: "self-hosted", Evidence: fleetEvidenceNotApplicable, Source: "local models have no subscription quota; capacity is controlled by the configured model server"},
	)
	if len(in.AntigravityAccounts) == 0 {
		rows = append(rows, fleetUsageRow{Provider: "antigravity", Account: agentaccount.DefaultName, Kind: "subscription", Window: "plan", Evidence: fleetEvidenceUnreported, Source: "Antigravity CLI does not expose a subscription-quota feed to Commandem"})
	}
	for _, a := range in.AntigravityAccounts {
		rows = append(rows, fleetAntigravityRow(a, in.Now))
	}
	// The transcript-derived figure is what the SUBSCRIPTION activity would
	// cost at list price. On a Max plan it is not a bill, so it is its own
	// row, never presented as API spend (the 2026-09-18 audit found it
	// labeled "anthropic api $2480 spent").
	if in.TokenCost != nil {
		rows = append(rows, fleetUsageRow{Provider: "claude", Kind: "estimate", Window: "7d", Evidence: fleetEvidenceEstimated, AmountUSD: in.TokenCost, AsOf: fleetStamp(in.TokenCostAt), Freshness: fleetAge(in.Now, in.TokenCostAt), Source: "list-price value of the last 7 days of claude transcripts (commandem tokens); NOT a bill on a subscription plan; cached up to 30 min"})
	}
	if in.TokenCost == nil && in.TokenCostUnavailable != "" {
		rows = append(rows, fleetUsageRow{Provider: "claude", Kind: "estimate", Window: "7d", Evidence: fleetEvidenceUnavailable, Source: "estimate unavailable (" + in.TokenCostUnavailable + "); `commandem usage --fleet` refreshes it"})
	}
	// API rows only where an API key is configured: on a subscription-only
	// machine an empty "anthropic api" row is noise, not honesty.
	if in.AnthropicAPIKey {
		r := fleetUsageRow{Provider: "anthropic", Kind: "api", Window: "7d", Evidence: fleetEvidenceUnreported, AsOf: fleetStamp(in.ReceiptsWritten), Freshness: fleetAge(in.Now, in.ReceiptsWritten), Source: "spent (ours, receipt-metered); no balance endpoint", ConsoleURL: "https://console.anthropic.com/settings/billing"}
		if observed["anthropic"] {
			amount := spend["anthropic"]
			r.AmountUSD = &amount
			r.Evidence = fleetEvidenceReported
		} else if !in.ReceiptsError {
			r.Source += "; no metered cost in the last 7 days"
		}
		if in.ReceiptsError {
			r.Evidence = fleetEvidenceUnavailable
			r.Source += "; receipt history incomplete; known spend is a lower bound"
		}
		rows = append(rows, r)
	}
	if in.OpenAIAPIKey {
		r := fleetUsageRow{Provider: "openai", Kind: "api", Window: "7d", Evidence: fleetEvidenceUnreported, AsOf: fleetStamp(in.ReceiptsWritten), Freshness: fleetAge(in.Now, in.ReceiptsWritten), Source: "spent (ours, receipt-metered); no balance endpoint", ConsoleURL: "https://platform.openai.com/usage"}
		if observed["openai"] {
			amount := spend["openai"]
			r.AmountUSD = &amount
			r.Evidence = fleetEvidenceReported
		} else if !in.ReceiptsError {
			r.Source += "; no metered cost in the last 7 days"
		}
		if in.ReceiptsError {
			r.Evidence = fleetEvidenceUnavailable
			r.Source += "; receipt history incomplete; known spend is a lower bound"
		}
		rows = append(rows, r)
	}
	if in.AWSConfigured {
		rows = append(rows, fleetUsageRow{Provider: "aws bedrock", Kind: "credits", Window: "billing", Evidence: fleetEvidenceUnavailable, Source: "Cost Explorer lags ~24h; credits: Billing > Credits", ConsoleURL: "https://console.aws.amazon.com/billing/home#/credits"})
	}
	return rows
}
func fleetModTime(path string) time.Time {
	if st, err := os.Stat(path); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}
func fleetAWSConfigured() bool {
	if os.Getenv("AWS_ACCESS_KEY_ID") != "" && os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
		return true
	}
	if os.Getenv("AWS_PROFILE") != "" || os.Getenv("AWS_WEB_IDENTITY_TOKEN_FILE") != "" {
		return true
	}
	home, _ := os.UserHomeDir()
	path := os.Getenv("AWS_SHARED_CREDENTIALS_FILE")
	if path == "" {
		path = filepath.Join(home, ".aws", "credentials")
	}
	b, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(b), "aws_access_key_id") && strings.Contains(string(b), "aws_secret_access_key")
}

func fleetProfiles(agent string) []agentaccount.Profile {
	profiles, err := agentaccount.List(agent)
	if err == nil && len(profiles) > 0 {
		return profiles
	}
	return []agentaccount.Profile{{Name: agentaccount.DefaultName}}
}

// fleetCodexProfiles lists Codex accounts by physical storage home. The default
// account is the real default Codex home, never an inherited CODEX_HOME: when
// commandem runs inside a named account's tab, List would resolve "default" to
// that named home and the fleet would label the named account's quota as the
// default's. Launch and default-selection semantics (List, RuntimeHome) are
// unchanged; only this read-side enumeration is explicit.
// The producer is private and passed explicitly so an otherwise unreachable
// empty result can be delivered by a bounded control without a global hook.
func fleetCodexProfiles(source func() ([]agentaccount.Profile, error)) ([]agentaccount.Profile, error) {
	profiles, err := source()
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, fmt.Errorf("no profiles returned")
	}
	return profiles, nil
}

func fleetHomeKey(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Clean(home)
}

// fleetCodexReportBound reports whether a cached figure may be served for the
// account bound to home. A recorded source home must match. A figure with no
// recorded home predates provenance: it is trusted only for a named account
// (whose home is fixed by its name) and never for "default", whose home the
// old resolver took from the inherited environment.
func fleetCodexReportBound(name, bound, recorded string) bool {
	if recorded == "" {
		return !strings.EqualFold(name, agentaccount.DefaultName)
	}
	return fleetHomeKey(recorded) == fleetHomeKey(bound)
}

func readCodexFleetAccounts(parent context.Context, profiles []agentaccount.Profile) []fleetCodexAccount {
	rows := make([]fleetCodexAccount, len(profiles))
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, profile := range profiles {
		rows[i] = fleetCodexAccount{Name: profile.Name, Home: profile.Home, Source: "not logged in; use the account sign-in action"}
		// Codex subscription auth is file-backed for Commandem-managed homes.
		// Presence is enough to decide whether a read-only RPC is worth starting;
		// credential contents never cross this boundary.
		if profile.Home == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(profile.Home, "auth.json")); err != nil {
			continue
		}
		wg.Add(1)
		go func(index int, selected agentaccount.Profile) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				rows[index].Source = "quota read timed out"
				return
			}
			report, err := agents.ReadCodexQuotaAt(ctx, selected.Home)
			if err != nil {
				rows[index].Source = "quota unavailable; check Codex sign-in"
				return
			}
			report.Account = selected.Name
			rows[index].Report = &report
			rows[index].Source = ""
		}(i, profile)
	}
	wg.Wait()
	return rows
}

func readFleetUsage(now time.Time) fleetUsageReport {
	return readFleetUsageContext(context.Background(), now)
}

func readFleetUsageContext(ctx context.Context, now time.Time) fleetUsageReport {
	return readFleetUsageMode(ctx, now, false)
}

// readFleetUsageCached is readFleetUsage that never recomputes the 7-day token
// estimate: it uses the cache when it is fresh (<30 min) and otherwise omits
// the estimate row. Week uses it because a cold recompute measured 18.9 s at
// load 77 (2026-11-04), as long as Week's own section deadline, and an
// abandoned computation never writes the cache, so Week alone could never warm
// it. The Home widget's `usage --fleet` tick keeps the cache warm.
func readFleetUsageCached(now time.Time) fleetUsageReport {
	return readFleetUsageMode(context.Background(), now, true)
}

// readFleetUsageNoProbe answers from caches alone: the per-account Claude usage
// cache, the last Codex quota snapshot a probing run saved, and the estimate
// cache. It starts no provider process, runs no setup inventory and writes
// nothing, so the app can call it on a timer (measured 18.9 s for the probing
// read under load, 2026-11-04). Every account row says whether its evidence is
// fresh, stale or absent.
func readFleetUsageNoProbe(now time.Time) fleetUsageReport {
	return readFleetUsageWith(context.Background(), now, true, true)
}

func readFleetUsageMode(ctx context.Context, now time.Time, cacheOnly bool) fleetUsageReport {
	return readFleetUsageWith(ctx, now, cacheOnly, false)
}

func readFleetUsageWith(ctx context.Context, now time.Time, cacheOnly, noProbe bool) fleetUsageReport {
	return readFleetUsageWithCodexSource(ctx, now, cacheOnly, noProbe, func() ([]agentaccount.Profile, error) {
		return agentaccount.StorageProfiles("codex")
	})
}

func readFleetUsageWithCodexSource(ctx context.Context, now time.Time, cacheOnly, noProbe bool,
	source func() ([]agentaccount.Profile, error)) fleetUsageReport {
	receipts, err := agents.RecentReceiptsStrict(0)
	claudeProfiles := fleetProfiles("claude")
	claudeAccounts := make([]fleetClaudeAccount, 0, len(claudeProfiles))
	for _, profile := range claudeProfiles {
		path := claudeUsageCachePathForAccount(profile.Name)
		claudeAccounts = append(claudeAccounts, fleetClaudeAccount{
			Name: profile.Name, Usage: loadClaudeRealUsageForAccount(profile.Name), Written: fleetModTime(path),
			Shape: agents.LoadWindowShape(profile.Name, now),
		})
	}
	codexProfiles, profileErr := fleetCodexProfiles(source)
	var codexAccounts []fleetCodexAccount
	if profileErr != nil {
		// No reliable enumeration means no reliable home or quota evidence.
		// Preserve the existing row shape and do not load, probe or save quota.
		codexAccounts = []fleetCodexAccount{{Name: agentaccount.DefaultName,
			Source: "Codex account profiles unavailable: " + profileErr.Error()}}
	} else if noProbe {
		codexAccounts = loadFleetCodexSnapshot(codexProfiles)
	} else {
		codexAccounts = readCodexFleetAccounts(ctx, codexProfiles)
		saveFleetCodexSnapshot(codexAccounts, now)
	}
	geminiProfiles := fleetProfiles("gemini")
	geminiAccounts := make([]fleetGeminiAccount, 0, len(geminiProfiles))
	for _, profile := range geminiProfiles {
		source := "profile configured; authentication not validated"
		if profile.Name == agentaccount.DefaultName {
			// The canary runs the setup inventory, which can start a process;
			// the no-probe read keeps to the recorded observations.
			if noProbe {
				source = "credentials not checked on a cached read"
			} else if canary := cliCanary("gemini"); canary != "" {
				source = canary
			} else {
				source = "credentials configured (not validated)"
			}
		}
		geminiAccounts = append(geminiAccounts, fleetGeminiAccount{Name: profile.Name, Source: source, LimitAt: agents.GeminiLimitAt(profile.Name)})
	}
	var antigravityAccounts []fleetAntigravityAccount
	// Local, mtime-bounded transcript reads; no CLI is launched, so the no-probe read keeps them.
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	agyLimits := agents.AntigravityLimits()
	if profiles, err := agentaccount.StorageProfiles("antigravity"); err == nil {
		for _, p := range profiles {
			acct := fleetAntigravityAccount{Name: p.Name, Summary: tokens.AntigravityUsage(p.Home, dayStart)}
			if l, ok := agyLimits[p.Name]; ok {
				acct.Limit = &l
			}
			antigravityAccounts = append(antigravityAccounts, acct)
		}
	}
	exhausted, at := agents.GeminiQuotaObservation()
	in := fleetUsageInputs{AntigravityAccounts: antigravityAccounts, Now: now, ClaudeAccounts: claudeAccounts, CodexAccounts: codexAccounts, GeminiAccounts: geminiAccounts, ReceiptsWritten: fleetModTime(support.Path("receipts.jsonl")), Receipts: receipts, ReceiptsError: err != nil, GeminiExhausted: exhausted, GeminiObserved: at, AWSConfigured: fleetAWSConfigured()}
	in.TokenCost, in.TokenCostAt, in.TokenCostUnavailable = fleetTokenEstimateMode(now, cacheOnly)
	in.AnthropicAPIKey = os.Getenv("ANTHROPIC_API_KEY") != ""
	in.OpenAIAPIKey = os.Getenv("OPENAI_API_KEY") != ""
	demotions, escalations := agents.RoleRoutingCounts(now, "")
	delegatedEdits := agents.DelegatedEdits(now)
	report := fleetUsageReport{Demotions: demotions, Escalations: escalations, SchemaVersion: 1, Rows: foldFleetUsage(in), ByRole: foldRoleSpend(receipts, now), DelegatedEdits: &delegatedEdits}
	if noProbe {
		report.Cache = labelFleetCache(report.Rows, claudeAccounts, codexAccounts, now)
	}
	return report
}

// labelFleetCache stamps each Claude and Codex subscription row with the state
// of the evidence behind it and returns the label for the report as a whole:
// empty when no account has cached evidence, stale when the newest evidence is
// older than fleetCacheStaleAfter, fresh otherwise.
func labelFleetCache(rows []fleetUsageRow, claude []fleetClaudeAccount, codex []fleetCodexAccount, now time.Time) *fleetUsageCacheInfo {
	observed := map[string]time.Time{}
	present := map[string]bool{}
	for _, a := range claude {
		if a.Usage != nil {
			present["claude/"+a.Name], observed["claude/"+a.Name] = true, a.Written
		}
	}
	for _, a := range codex {
		if a.Report != nil {
			present["codex/"+a.Name], observed["codex/"+a.Name] = true, a.Report.CheckedAt
		}
	}
	state := func(at time.Time) string {
		if at.IsZero() || now.Sub(at) > fleetCacheStaleAfter {
			return fleetCacheStale
		}
		return fleetCacheFresh
	}
	for i := range rows {
		r := &rows[i]
		if r.Kind != "subscription" || (r.Provider != "claude" && r.Provider != "codex") || r.Evidence == fleetEvidenceNotApplicable {
			continue
		}
		key := r.Provider + "/" + r.Account
		if !present[key] {
			r.CacheState = fleetCacheEmpty
			continue
		}
		r.CacheState = state(observed[key])
		r.Source += "; cached read, no new probe"
	}
	info := &fleetUsageCacheInfo{State: fleetCacheEmpty, StaleAfterSeconds: int64(fleetCacheStaleAfter / time.Second),
		Detail: "no account usage is cached yet; a chat turn or `commandem usage --fleet` fills it"}
	var newest time.Time
	for _, at := range observed {
		if at.After(newest) {
			newest = at
		}
	}
	if len(present) > 0 {
		info.State, info.AsOf = state(newest), fleetStamp(newest)
		info.Detail = "cached account usage; no provider was probed"
		if info.State == fleetCacheStale {
			info.Detail = "cached account usage is older than 15 minutes; a chat turn or `commandem usage --fleet` refreshes it"
		}
	}
	return info
}

// The Codex quota is a live RPC with no cache of its own, so a probing fleet
// read saves what it saw and the no-probe read serves that back with its
// original check time. A failed probe keeps the account's last good report:
// the row then reads as stale by age instead of losing its number.
const fleetCodexSnapshotVersion = 1

type fleetCodexSnapshot struct {
	SchemaVersion int                         `json:"schema_version"`
	WrittenAt     time.Time                   `json:"written_at"`
	Accounts      []fleetCodexSnapshotAccount `json:"accounts"`
}

type fleetCodexSnapshotAccount struct {
	Name   string                   `json:"name"`
	Report *agents.CodexQuotaReport `json:"report,omitempty"`
	// SourceHome is the Codex home Report was read from. Added after schema 1
	// shipped (additive; absent in older files, which are then not trusted for
	// the default account).
	SourceHome string `json:"source_home,omitempty"`
}

func fleetCodexSnapshotPath() string { return support.Path("usage_fleet_codex.json") }

// readFleetCodexSnapshot returns ok=false when the file must not be rewritten:
// it is stamped by a newer schema than this binary knows.
func readFleetCodexSnapshot() (snapshot fleetCodexSnapshot, ok bool) {
	b, err := os.ReadFile(fleetCodexSnapshotPath())
	if err != nil {
		return fleetCodexSnapshot{}, true
	}
	if json.Unmarshal(b, &snapshot) != nil {
		// A cache this verb fully regenerates: keep the bytes aside, read empty.
		_, _ = store.QuarantineCorrupt(fleetCodexSnapshotPath())
		return fleetCodexSnapshot{}, true
	}
	if snapshot.SchemaVersion > fleetCodexSnapshotVersion {
		return fleetCodexSnapshot{}, false
	}
	return snapshot, true
}

func saveFleetCodexSnapshot(accounts []fleetCodexAccount, now time.Time) {
	previous, writable := readFleetCodexSnapshot()
	if !writable {
		return
	}
	last := map[string]fleetCodexSnapshotAccount{}
	for _, a := range previous.Accounts {
		last[a.Name] = a
	}
	next := fleetCodexSnapshot{SchemaVersion: fleetCodexSnapshotVersion, WrittenAt: now.UTC(), Accounts: []fleetCodexSnapshotAccount{}}
	for _, a := range accounts {
		report, home := a.Report, a.Home
		if report == nil {
			// A failed probe keeps the last known figure only if it was read
			// from the home this account is bound to now.
			if prev := last[a.Name]; prev.Report != nil && fleetCodexReportBound(a.Name, a.Home, prev.SourceHome) {
				report, home = prev.Report, a.Home
			}
		}
		if report != nil {
			next.Accounts = append(next.Accounts, fleetCodexSnapshotAccount{Name: a.Name, Report: report, SourceHome: home})
		}
	}
	if len(next.Accounts) == 0 && len(previous.Accounts) == 0 {
		return
	}
	if b, err := json.Marshal(next); err == nil {
		_ = store.WriteAtomic(fleetCodexSnapshotPath(), b, 0o600)
	}
}

func loadFleetCodexSnapshot(profiles []agentaccount.Profile) []fleetCodexAccount {
	// The no-probe read never writes, so a corrupt file is only read as empty
	// here; the next probing run quarantines it.
	var snapshot fleetCodexSnapshot
	if b, err := os.ReadFile(fleetCodexSnapshotPath()); err == nil {
		if json.Unmarshal(b, &snapshot) != nil {
			snapshot = fleetCodexSnapshot{}
		}
	}
	saved := map[string]fleetCodexSnapshotAccount{}
	for _, a := range snapshot.Accounts {
		saved[a.Name] = a
	}
	rows := make([]fleetCodexAccount, len(profiles))
	for i, profile := range profiles {
		rows[i] = fleetCodexAccount{Name: profile.Name, Home: profile.Home,
			Source: "no cached Codex quota; `commandem usage --fleet` refreshes it"}
		// A figure recorded against a different home (or, for default, with no
		// recorded home) is unknown until a probing run refreshes it.
		if c, ok := saved[profile.Name]; ok && c.Report != nil {
			if fleetCodexReportBound(profile.Name, profile.Home, c.SourceHome) {
				rows[i].Report = c.Report
			} else {
				rows[i].Source = "cached Codex quota was read from another account home; `commandem usage --fleet` refreshes it"
			}
		}
	}
	return rows
}

// fleetTokenEstimate is the 7-day list-price estimate from every project's
// claude transcripts. tokens.Build parses every transcript across every
// registered repo and measured 5.2 s on the owner's machine (2026-09-18
// audit); the Home widget shells `usage --fleet` on its slow tick (every
// 20-80 s), so an uncached call would spend more CPU than the agents it
// reports on. Cached under the support dir for fleetTokenCacheTTL; the row's
// as_of stamp is the cache time, so the number is never presented as fresher
// than it is. `usage --fleet --refresh-estimate` bypasses the cache.
const fleetTokenCacheTTL = 30 * time.Minute

type fleetTokenCache struct {
	ComputedAt time.Time `json:"computed_at"`
	CostUSD    float64   `json:"cost_usd"`
	Turns      int       `json:"turns"`
}

var fleetTokenCacheRefresh = false

func fleetTokenEstimate(now time.Time) (*float64, time.Time) {
	v, at, _ := fleetTokenEstimateMode(now, false)
	return v, at
}

// fleetTokenEstimateMode: cacheOnly returns (nil, zero) instead of recomputing
// when the cache is missing or stale, so no estimate is ever shown unlabeled.
func fleetTokenEstimateMode(now time.Time, cacheOnly bool) (*float64, time.Time, string) {
	path := support.Path("usage_fleet_tokens.json")
	stale := ""
	if !fleetTokenCacheRefresh {
		if b, err := os.ReadFile(path); err == nil {
			var c fleetTokenCache
			if json.Unmarshal(b, &c) == nil {
				if now.Sub(c.ComputedAt) < fleetTokenCacheTTL {
					if c.Turns == 0 {
						return nil, c.ComputedAt, ""
					}
					v := c.CostUSD
					return &v, c.ComputedAt, ""
				}
				stale = "cache older than 30 min"
			}
		}
	}
	if cacheOnly {
		if stale == "" {
			stale = "not computed yet"
		}
		return nil, time.Time{}, stale
	}
	configs, err := registry.Load()
	if err != nil {
		return nil, time.Time{}, "registry unreadable"
	}
	var projects []tokens.Project
	for _, c := range configs {
		projects = append(projects, tokens.Project{Name: c.Name, WorkingDir: c.WorkingDir})
	}
	rep := tokens.Build(projects, now.AddDate(0, 0, -7))
	c := fleetTokenCache{ComputedAt: now, CostUSD: rep.Total.CostUSD, Turns: rep.Total.Turns}
	if b, err := json.Marshal(c); err == nil {
		_ = store.WriteAtomic(path, b, 0o600)
	}
	if rep.Total.Turns == 0 {
		return nil, now, ""
	}
	v := rep.Total.CostUSD
	return &v, now, ""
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

type roleSpend struct {
	Role    string  `json:"role"`
	CostUSD float64 `json:"cost_usd"`
}

// Legacy unlabeled receipts remain unassigned; no invented role attribution.
func foldRoleSpend(receipts []agents.Receipt, now time.Time) []roleSpend {
	sums := map[string]float64{}
	for _, r := range receipts {
		if r.Role == "" || r.FinishedAt.Before(now.AddDate(0, 0, -7)) || r.FinishedAt.After(now) {
			continue
		}
		sums[r.Role] += r.CostUSD
	}
	rows := make([]roleSpend, 0, len(sums))
	for role, cost := range sums {
		rows = append(rows, roleSpend{role, cost})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Role < rows[j].Role })
	return rows
}
