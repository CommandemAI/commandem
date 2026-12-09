// Package usagefleet derives the fleet-wide subscription and spend rows behind
// `commandem usage --fleet --json`, so other callers (the model-pool picker)
// can reuse the same evidence and thresholds. The wire shape is frozen and
// pinned by a golden test in cmd/commandem.
package usagefleet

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

// ClaudeWindow is one captured Claude rate-limit window. ResetsAt is the unix
// time the window next resets AS OF CAPTURE; a reader drops a window whose
// reset has passed (a pre-reset high is not current).
type ClaudeWindow struct {
	UsedPercentage float64 `json:"used_percentage"`
	Status         string  `json:"status,omitempty"`
	ResetsAt       int64   `json:"resets_at,omitempty"`
}

// ClaudeUsage is the ground-truth subscription usage `commandem statusline`
// harvested: the numbers Claude shows in /usage, not an activity estimate.
type ClaudeUsage struct {
	CapturedAt     string        `json:"captured_at"`
	Model          string        `json:"model,omitempty"`
	FiveHour       *ClaudeWindow `json:"five_hour,omitempty"`
	SevenDay       *ClaudeWindow `json:"seven_day,omitempty"`
	SevenDayOpus   *ClaudeWindow `json:"seven_day_opus,omitempty"`
	SevenDaySonnet *ClaudeWindow `json:"seven_day_sonnet,omitempty"`
}

// Sources are the reads that live in the command layer (the statusline cache
// parser and the CLI setup canary). They are injected so this package never
// imports the verb layer. CodexProfiles is optional: nil lists storage homes.
type Sources struct {
	// ClaudeUsage loads one account's cached usage, or nil when absent.
	ClaudeUsage func(account string) *ClaudeUsage
	// GeminiCanary returns a credentials note for the default Gemini account,
	// or "" when it has nothing to say. It may start a process, so it is only
	// called on a probing read.
	GeminiCanary  func() string
	CodexProfiles func() ([]agentaccount.Profile, error)
}

type Row struct {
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
	// BillingKind is the meter the row's account signs in to (additive):
	// "subscription" or "api_credits", from the profile's sign-in. Set on
	// Claude account rows only.
	BillingKind string `json:"billing_kind,omitempty"`
	// Plan (additive) names the subscription plan a quota row belongs to
	// (Grok: "SuperGrok"), read from the provider's own panel.
	Plan string `json:"plan,omitempty"`
	// SessionTotals carries observed Grok session counters separately from the plan quota.
	SessionTotals *GrokSessionTotals `json:"session_totals,omitempty"`
	// SameQuotaAs (additive) names other accounts of this provider that report
	// identical quota buckets to the second, so they are very likely one
	// sign-in. Set on Antigravity rows only.
	SameQuotaAs []string `json:"same_quota_as,omitempty"`
}

// Wire vocabulary pinned in contract/vocab.json (usage_limit_states,
// usage_cache_states) and asserted on both sides.
const (
	LimitOK      = "ok"
	LimitNear    = "near"
	LimitAt      = "at"
	LimitUnknown = "unknown"

	CacheFresh = "fresh"
	CacheStale = "stale"
	CacheEmpty = "empty"

	// Passive account/lane JOIN coverage is distinct from quota cache age.
	// Pinned to usage_lane_coverage_states in contract/vocab.json.
	LaneCoverageAvailable = chatlanes.SourceAvailable
	LaneCoverageMissing   = chatlanes.SourceMissing
	LaneCoverageInvalid   = chatlanes.SourceInvalid
	LaneCoveragePartial   = "partial"
	LaneCoverageStale     = "stale"

	LimitNearPct = 90.0
	LimitAtPct   = 95.0
	// CacheStaleAfter is when cached account evidence stops being shown as
	// current. Claude evidence is captured per turn, so an idle account goes
	// stale; the number is kept and labelled, never dropped.
	CacheStaleAfter = 15 * time.Minute
)

func LimitState(r Row) string {
	switch {
	case r.UsedPct == nil:
		return LimitUnknown
	case *r.UsedPct >= LimitAtPct:
		return LimitAt
	case *r.UsedPct >= LimitNearPct:
		return LimitNear
	}
	return LimitOK
}

// CacheInfo labels a no-probe report as a whole, so an empty or stale
// cache can never be read as "nothing is in use".
type CacheInfo struct {
	State             string `json:"state"`
	AsOf              string `json:"as_of,omitempty"`
	StaleAfterSeconds int64  `json:"stale_after_seconds"`
	Detail            string `json:"detail"`
}

const (
	EvidenceReported      = "reported"
	EvidenceObserved      = "observed"
	EvidenceEstimated     = "estimated"
	EvidenceUnreported    = "unreported"
	EvidenceUnavailable   = "unavailable"
	EvidenceNotApplicable = "not_applicable"
)

type ClaudeAccount struct {
	Name    string
	Usage   *ClaudeUsage
	Written time.Time
	// Billing is agentaccount.ClaudeHomeBillingKind for the profile home. An
	// api_credits account gets a spend row, never 5h/7d percentages.
	Billing string
	// Shape is the account-bound window-shape evidence (agents.LoadWindowShape).
	// The zero value says nothing, so a row keeps today's "unreported".
	Shape agents.WindowShape
}
type CodexAccount struct {
	Name   string
	Report *agents.CodexQuotaReport
	Source string
	// Home is the concrete Codex home Report was read from (or, for a row with
	// no report, the home this account is bound to). It is stored beside the
	// cached figure so a row labelled with one account can never silently show
	// another account's quota.
	Home string
}
type GeminiAccount struct {
	Name    string
	Source  string
	LimitAt time.Time
}

// AntigravityAccount is one Antigravity account's own step-log activity
// (internal/tokens.AntigravityUsage). Antigravity reports no quota, so this is
// activity text on an "unreported" row, never a percentage.
type AntigravityAccount struct {
	Name    string
	Summary tokens.AntigravitySummary
	// Limit is the account's recorded quota error (agents.AntigravityLimits).
	// It only matters while its reset is in the future.
	Limit *agents.AntigravityLimit
	// Quota is the opt-in `agy usage` report when enabled in settings.toml.
	Quota *agents.AntigravityQuotaReport
	// SameQuotaAs names the other accounts whose quota report is identical to
	// this one (MarkSameQuota).
	SameQuotaAs []string
}

// MarkSameQuota fills SameQuotaAs on every account whose bucket fingerprint
// (remaining fractions and reset times) matches another account's. Accounts
// with no report never match.
func MarkSameQuota(accts []AntigravityAccount) {
	for i := range accts {
		accts[i].SameQuotaAs = nil
		fp := accts[i].Quota.Fingerprint()
		if fp == "" {
			continue
		}
		for j := range accts {
			if j != i && accts[j].Quota.Fingerprint() == fp {
				accts[i].SameQuotaAs = append(accts[i].SameQuotaAs, accts[j].Name)
			}
		}
	}
}

func sameQuotaNote(a AntigravityAccount) string {
	if len(a.SameQuotaAs) == 0 {
		return ""
	}
	return "; same quota as " + strings.Join(a.SameQuotaAs, " and ") + "; likely one sign-in"
}

// AntigravityRows returns four rows across both Antigravity families
// ("Gemini Models" and "Claude and GPT models", weekly and 5h each) when Quota
// is present. Epoch-0 inactive windows emit EvidenceNotApplicable ("--", never
// 1969 or 0%), and missing fields stay EvidenceUnreported (LimitUnknown).
func AntigravityRows(a AntigravityAccount, now time.Time) []Row {
	if a.Quota != nil && a.Quota.HasAnyWindow() {
		type slot struct {
			window string
			win    *agents.AntigravityQuotaWindow
		}
		slots := []slot{
			{agents.AntigravityFamilyGemini + " · weekly", a.Quota.Gemini.Weekly},
			{agents.AntigravityFamilyGemini + " · 5h", a.Quota.Gemini.FiveHour},
			{agents.AntigravityFamilyClaudeGPT + " · weekly", a.Quota.ClaudeGPT.Weekly},
			{agents.AntigravityFamilyClaudeGPT + " · 5h", a.Quota.ClaudeGPT.FiveHour},
		}
		out := make([]Row, 0, len(slots))
		for _, s := range slots {
			if s.win == nil {
				out = append(out, Row{
					Provider:   "antigravity",
					Account:    a.Name,
					Kind:       "subscription",
					Window:     s.window,
					Evidence:   EvidenceUnreported,
					AsOf:       a.Quota.AsOf,
					Source:     agents.AntigravityUsageSource + "; window not reported",
					LimitState: LimitUnknown,
				})
				continue
			}
			src := s.win.Source
			if src == "" {
				src = a.Quota.Source
			}
			asOf := s.win.AsOf
			if asOf == "" {
				asOf = a.Quota.AsOf
			}
			if s.win.NotApplicable {
				out = append(out, Row{
					Provider: "antigravity",
					Account:  a.Name,
					Kind:     "subscription",
					Window:   s.window,
					Evidence: EvidenceNotApplicable,
					UsedPct:  nil,
					ResetsAt: "--",
					AsOf:     asOf,
					Source:   src + "; no active window (--)",
				})
				continue
			}
			if s.win.Disabled {
				out = append(out, Row{
					Provider: "antigravity",
					Account:  a.Name,
					Kind:     "subscription",
					Window:   s.window,
					Evidence: EvidenceNotApplicable,
					ResetsAt: "--",
					AsOf:     asOf,
					Source:   src + "; window disabled by Antigravity",
				})
				continue
			}
			if s.win.UsedPct == nil {
				out = append(out, Row{
					Provider:   "antigravity",
					Account:    a.Name,
					Kind:       "subscription",
					Window:     s.window,
					Evidence:   EvidenceUnreported,
					AsOf:       asOf,
					Source:     src + "; window not reported",
					LimitState: LimitUnknown,
				})
				continue
			}
			v := *s.win.UsedPct
			rowSrc := src
			if s.win.RemainingPct != nil {
				rowSrc = fmt.Sprintf("%s; %s%% remaining", src, strconv.FormatFloat(*s.win.RemainingPct, 'f', -1, 64))
			}
			out = append(out, Row{
				Provider: "antigravity",
				Account:  a.Name,
				Kind:     "subscription",
				Window:   s.window,
				Evidence: EvidenceReported,
				UsedPct:  &v,
				ResetsAt: s.win.ResetsAt,
				AsOf:     asOf,
				Source:   rowSrc,
			})
		}
		if note := sameQuotaNote(a); note != "" {
			for i := range out {
				out[i].Source += note
				out[i].SameQuotaAs = a.SameQuotaAs
			}
		}
		return out
	}
	return []Row{AntigravityRow(a, now)}
}

func AntigravityRow(a AntigravityAccount, now time.Time) Row {
	const noQuota = "quota percentage and reset are not reported by Antigravity"
	src := ""
	if a.Summary.Evidence == "observed" {
		src = fmt.Sprintf("observed today (not a quota): %d model steps in %d conversations, %s input, %s cached, %s output tokens (read from Antigravity's own step log)",
			a.Summary.Steps, a.Summary.Conversations, Group(a.Summary.InputTokens), Group(a.Summary.CacheReadTokens), Group(a.Summary.OutputTokens))
	} else {
		src = a.Summary.Gap
		if src == "" {
			src = "activity unavailable"
		}
	}
	if a.Summary.Evidence == "observed" && a.Summary.Gap != "" {
		src += "; " + a.Summary.Gap
	}
	// A recorded quota error whose reset is still ahead is actively at limit;
	// past-reset hits remain visible as the last recorded limit hit.
	if a.Limit != nil {
		if reset, err := time.Parse(time.RFC3339, a.Limit.ResetsAt); err == nil && reset.After(now) {
			detail := "Antigravity reported 'quota reached'; resets " + reset.Local().Format("Mon Jan 2 3:04 PM")
			if a.Summary.Evidence == "observed" {
				detail += "; " + src
			}
			return Row{Provider: "antigravity", Account: a.Name, Kind: "subscription", Window: "plan",
				Evidence: EvidenceReported, ResetsAt: Stamp(reset), AsOf: a.Limit.LimitedAt,
				Source: detail}
		}
		if a.Limit.LimitedAt != "" {
			hit := "last recorded limit hit at " + a.Limit.LimitedAt
			if a.Limit.ResetsAt != "" {
				hit += " (reset " + a.Limit.ResetsAt + ")"
			}
			return Row{Provider: "antigravity", Account: a.Name, Kind: "subscription", Window: "plan",
				Evidence: EvidenceUnreported, AsOf: a.Limit.LimitedAt,
				Source: src + "; " + hit + "; " + noQuota}
		}
	}
	return Row{Provider: "antigravity", Account: a.Name, Kind: "subscription", Window: "plan",
		Evidence: EvidenceUnreported, Source: src + "; " + noQuota}
}

// Group writes n with comma thousands separators.
func Group(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

type Report struct {
	Demotions      int         `json:"demotions"`
	Escalations    int         `json:"escalations"`
	DelegatedEdits *int        `json:"delegated_edits,omitempty"`
	ByRole         []RoleSpend `json:"by_role,omitempty"`
	SchemaVersion  int         `json:"schema_version"`
	Rows           []Row       `json:"rows"`
	// Cache is present only on the no-probe read (`usage --fleet --cached`).
	Cache *CacheInfo `json:"cache,omitempty"`
	// LanesAtLimit is set by the usage verb only: which accounts at their limit
	// have chats on them. A pointer so "none" is an empty list, not an absent key.
	LanesAtLimit       *[]LanesAtLimit `json:"lanes_at_limit,omitempty"`
	LanesAtLimitStatus string          `json:"lanes_at_limit_status,omitempty"`
	// Source readability above keeps its frozen meaning. Coverage separately
	// qualifies the freshness/completeness of the passive account/quota JOIN.
	LanesAtLimitCoverage string `json:"lanes_at_limit_coverage,omitempty"`
	// SameAccount (additive) lists named accounts of one provider that are
	// signed in as the same account (hash comparison of a non-secret identifier,
	// never a token). Absent when there is no duplicate or no identifier.
	SameAccount []agentaccount.SameAccountGroup `json:"same_account,omitempty"`
}

// SameAccount compares the non-secret account fingerprints of every named
// account, per provider that has one (Codex, Claude), and returns the groups of
// two or more signed in as the same account. Unknown never groups; an unreadable
// provider is skipped. It reads auth/config files in memory only.
func SameAccount() []agentaccount.SameAccountGroup {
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

// LanesAtLimit answers "which chats sit on an account that cannot act"
// (the 2026-10-30 silent lane). Tabs counts running chats from the lane ledger
// plus open tabs that have not started, each once.
type LanesAtLimit struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Tabs     int    `json:"tabs"`
}

type ChatOnAccount struct{ Provider, Account, Key string }

// FoldLanesAtLimit joins chats to the accounts whose rows are at their limit.
// A chat with no recorded account is unknown and is not counted.
func FoldLanesAtLimit(rows []Row, chats []ChatOnAccount) []LanesAtLimit {
	limited := map[string]bool{}
	for _, r := range rows {
		if r.Kind == "subscription" && r.Account != "" && r.LimitState == LimitAt {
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
	out := []LanesAtLimit{}
	for id, keys := range seen {
		provider, account, _ := strings.Cut(id, "\x00")
		out = append(out, LanesAtLimit{Provider: provider, Account: account, Tabs: len(keys)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Account < out[j].Account
	})
	return out
}

// ReadChatsOnAccounts reads the two passive chat reports. Neither proves a
// chat is alive; the count is what the app last recorded.
func ReadChatsOnAccounts(now time.Time) ([]ChatOnAccount, string) {
	chats, sourceStatus, _ := ReadChatsOnAccountsWithCoverage(now)
	return chats, sourceStatus
}

// Return source readability separately from JOIN qualification. A readable old
// ledger remains available even when accounts, mounts, or quota are incomplete.
func ReadChatsOnAccountsWithCoverage(now time.Time) ([]ChatOnAccount, string, string) {
	chats := []ChatOnAccount{}
	ledgerPath := support.InspectionPath("chat_processes.json")
	snapshot, err := chatlanes.Read(ledgerPath)
	status := snapshot.SourceStatus
	if err != nil {
		status = LaneCoverageInvalid
	}
	sourceStatus := status
	if status == LaneCoverageAvailable && len(snapshot.Warnings) > 0 {
		status = LaneCoveragePartial
	}
	if info, e := os.Lstat(ledgerPath); e != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < 0 || now.Sub(info.ModTime()) > chatlanes.OpenPresenceMaxAge {
		if status == LaneCoverageAvailable {
			status = LaneCoverageStale
		}
	}
	for _, lane := range snapshot.Lanes {
		if lane.Agent == nil || lane.Account == nil || *lane.Agent == "" || *lane.Account == "" {
			if status == LaneCoverageAvailable {
				status = LaneCoveragePartial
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
			if status == LaneCoverageAvailable {
				status = LaneCoveragePartial
			}
			continue
		}
		chats = append(chats, ChatOnAccount{Provider: *lane.Agent, Account: *lane.Account, Key: key})
	}
	openPath := support.InspectionPath("chat_open_tabs")
	open := chatlanes.ReadOpenTabs(openPath, now)
	if open.SourceStatus != LaneCoverageAvailable || len(open.Warnings) > 0 {
		if status == LaneCoverageAvailable {
			status = LaneCoveragePartial
		}
	}
	if info, e := os.Lstat(openPath); e != nil || !info.IsDir() || now.Sub(info.ModTime()) < 0 || now.Sub(info.ModTime()) > chatlanes.OpenPresenceMaxAge {
		if status == LaneCoverageAvailable {
			status = LaneCoverageStale
		}
	}
	for _, tab := range open.Tabs {
		if tab.Account == "" {
			if status == LaneCoverageAvailable {
				status = LaneCoveragePartial
			}
			continue
		}
		chats = append(chats, ChatOnAccount{Provider: tab.Agent, Account: tab.Account, Key: tab.PreferenceKey})
	}
	return chats, sourceStatus, status
}

// Coverage qualifies the JOIN, not the quota threshold. Retain positive records
// even when another account/source is unknown; no incomplete report proves zero.
func LanesAtLimitCoverage(rows []Row, chats []ChatOnAccount, sourceStatus string, now time.Time) string {
	if sourceStatus != LaneCoverageAvailable {
		return sourceStatus
	}
	byAccount := map[string][]Row{}
	for _, r := range rows {
		if r.Kind == "subscription" {
			byAccount[r.Provider+"\x00"+r.Account] = append(byAccount[r.Provider+"\x00"+r.Account], r)
		}
	}
	for _, c := range chats {
		if c.Account == "" || c.Provider == "" || c.Key == "" {
			return LaneCoveragePartial
		}
		quota := byAccount[c.Provider+"\x00"+c.Account]
		if len(quota) == 0 {
			return LaneCoveragePartial
		}
		for _, r := range quota {
			if r.UsedPct == nil || r.LimitState == LimitUnknown || r.CacheState == CacheEmpty || r.CacheState == CacheStale {
				return LaneCoveragePartial
			}
			known := false
			if r.Freshness != nil && *r.Freshness >= 0 && *r.Freshness <= int64(CacheStaleAfter/time.Second) {
				known = true
			}
			if r.AsOf != "" {
				at, e := time.Parse(time.RFC3339, r.AsOf)
				if e != nil || now.Sub(at) < 0 || now.Sub(at) > CacheStaleAfter {
					return LaneCoveragePartial
				}
				known = true
			}
			if !known {
				return LaneCoveragePartial
			}
		}
	}
	return LaneCoverageAvailable
}

type Inputs struct {
	Now            time.Time
	ClaudeAccounts []ClaudeAccount
	CodexAccounts  []CodexAccount
	GeminiAccounts []GeminiAccount
	// AntigravityAccounts is empty on a cached read or when profiles cannot be
	// listed; the single default row then keeps its original text.
	AntigravityAccounts []AntigravityAccount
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
	// AWSBudget is set only when AWS is configured; nil keeps the old rows.
	AWSBudget *AWSBudgetReading
}

func Age(now, written time.Time) *int64 {
	if written.IsZero() {
		return nil
	}
	n := max(int64(0), int64(now.Sub(written).Seconds()))
	return &n
}
func Stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func CodexWindowLabel(window *agents.CodexQuotaWindow) string {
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

func FoldCodexAccount(account CodexAccount, now time.Time) []Row {
	unknown := func(source string) []Row {
		if source == "" {
			source = "quota unavailable; check Codex sign-in"
		}
		return []Row{{Provider: "codex", Account: account.Name, Kind: "subscription", Window: "plan", Evidence: EvidenceUnavailable, Source: source}}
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
	rows := []Row{}
	for _, window := range []*agents.CodexQuotaWindow{snapshot.Primary, snapshot.Secondary} {
		if window == nil {
			continue
		}
		r := Row{
			Provider: "codex", Account: account.Name, Kind: "subscription",
			Window: CodexWindowLabel(window), AsOf: Stamp(report.CheckedAt),
			Evidence:  EvidenceReported,
			Freshness: Age(now, report.CheckedAt),
			Source:    "read-only Codex account quota RPC; no model turn",
		}
		pct := window.UsedPercent
		r.UsedPct = &pct
		if window.ResetsAt != nil {
			reset := time.Unix(*window.ResetsAt, 0)
			r.ResetsAt = Stamp(reset)
			if !reset.After(now) {
				r.UsedPct = nil
				r.Evidence = EvidenceUnavailable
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

// ClaudeCreditRow is the one row a prepaid Console (API-credit) Claude account
// shows: what Commandem's receipts spent through it in the last 7 days. There
// is no balance endpoint, so the balance is not claimed, and no subscription
// percentage is ever shown for it.
func ClaudeCreditRow(account ClaudeAccount, in Inputs) Row {
	r := Row{Provider: "anthropic", Account: account.Name, Kind: "api", Window: "7d", Evidence: EvidenceUnreported,
		AsOf: Stamp(in.ReceiptsWritten), Freshness: Age(in.Now, in.ReceiptsWritten), BillingKind: agentaccount.BillingAPICredits,
		Source:     "API credits (Console sign-in); spent (ours, receipt-metered); no balance endpoint",
		ConsoleURL: "https://console.anthropic.com/settings/billing"}
	spent, seen := 0.0, false
	for _, rc := range in.Receipts {
		name := rc.Account
		if name == "" {
			name = agentaccount.DefaultName
		}
		if !strings.EqualFold(name, account.Name) || rc.CostUSD <= 0 || rc.FinishedAt.After(in.Now) || rc.FinishedAt.Before(in.Now.AddDate(0, 0, -7)) {
			continue
		}
		if a := strings.ToLower(rc.Agent); a != "" && a != "claude" {
			continue
		}
		spent += rc.CostUSD
		seen = true
	}
	if seen {
		r.AmountUSD = &spent
		r.Evidence = EvidenceReported
	} else if !in.ReceiptsError {
		r.Source += "; no metered cost in the last 7 days"
	}
	if in.ReceiptsError {
		r.Evidence = EvidenceUnavailable
		r.Source += "; receipt history incomplete; known spend is a lower bound"
	}
	return r
}

func Fold(in Inputs) []Row {
	rows := foldRows(in)
	for i := range rows {
		if rows[i].LimitState == "" {
			rows[i].LimitState = LimitState(rows[i])
		}
		// A reported Antigravity row with no percentage is a recorded limit hit
		// that has not lifted yet (AntigravityRow), so it is at the limit.
		if rows[i].Provider == "antigravity" && rows[i].Evidence == EvidenceReported && rows[i].UsedPct == nil {
			rows[i].LimitState = LimitAt
		}
	}
	return rows
}

func foldRows(in Inputs) []Row {
	rows := []Row{}
	claudeAccounts := in.ClaudeAccounts
	if len(claudeAccounts) == 0 {
		claudeAccounts = []ClaudeAccount{{Name: agentaccount.DefaultName}}
	}
	for _, account := range claudeAccounts {
		if account.Billing == agentaccount.BillingAPICredits {
			rows = append(rows, ClaudeCreditRow(account, in))
			continue
		}
		for _, window := range []string{"5h", "7d"} {
			r := Row{Provider: "claude", Account: account.Name, Kind: "subscription", Window: window, Evidence: EvidenceUnreported, Source: "account usage cache; no current window captured"}
			if account.Billing == agentaccount.BillingSubscription {
				r.BillingKind = account.Billing
			}
			shapeKey := agents.WindowFiveHour
			if window == "7d" {
				shapeKey = agents.WindowSevenDay
			}
			var w *ClaudeWindow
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
				r.Evidence = EvidenceNotApplicable
				r.Source = "this account has no " + window + " window: " + account.Shape.Windows[shapeKey].Reason
				rows = append(rows, r)
				continue
			}
			if account.Usage == nil {
				rows = append(rows, r)
				continue
			}
			r.AsOf = account.Usage.CapturedAt
			// Freshness follows the capture that supplied the percentage, not
			// this profile's own file mtime. Same-login profiles share one
			// capture; a sibling file can be the only one still written
			// (2026-11-30: Weekly 11% beside a November 27 file frozen at 100%).
			r.Freshness = Age(in.Now, claudeEvidenceTime(account.Usage, account.Written))
			if w != nil && (w.ResetsAt == 0 || w.ResetsAt > in.Now.Unix()) {
				pct := w.UsedPercentage
				r.UsedPct = &pct
				r.Evidence = EvidenceReported
				r.Source = "account usage cache; live per-turn capture, not a new probe"
				if w.ResetsAt > 0 {
					r.ResetsAt = Stamp(time.Unix(w.ResetsAt, 0))
				}
			} else if w != nil {
				r.Evidence = EvidenceUnavailable
				r.Source = "account usage cache; reported window has reset, awaiting a fresh capture"
			}
			rows = append(rows, r)
		}
	}
	codexAccounts := in.CodexAccounts
	if len(codexAccounts) == 0 {
		codexAccounts = []CodexAccount{{Name: agentaccount.DefaultName, Source: "quota unavailable"}}
	}
	for _, account := range codexAccounts {
		rows = append(rows, FoldCodexAccount(account, in.Now)...)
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
	// Antigravity comes before Gemini. They are separate agents (Google moved
	// personal accounts from Gemini CLI to Antigravity; Gemini uses an API key).
	if len(in.AntigravityAccounts) == 0 {
		rows = append(rows, Row{Provider: "antigravity", Account: agentaccount.DefaultName, Kind: "subscription", Window: "plan", Evidence: EvidenceUnreported, Source: "Antigravity CLI does not expose a subscription-quota feed to Commandem"})
	}
	for _, a := range in.AntigravityAccounts {
		rows = append(rows, AntigravityRows(a, in.Now)...)
	}
	geminiAccounts := in.GeminiAccounts
	if len(geminiAccounts) == 0 {
		geminiAccounts = []GeminiAccount{{Name: agentaccount.DefaultName, Source: "authentication not validated"}}
	}
	for _, account := range geminiAccounts {
		g := Row{Provider: "gemini", Account: account.Name, Kind: "subscription", Window: "plan", Evidence: EvidenceUnreported, Source: account.Source + "; Gemini API key route, separate from Antigravity; quota percentage and reset are not reported by Gemini"}
		if len(geminiAccounts) == 1 {
			g.AsOf, g.Freshness = Stamp(in.GeminiObserved), Age(in.Now, in.GeminiObserved)
			if in.ReceiptsError {
				g.Source += "; receipts unavailable; request count unknown"
			} else {
				g.Source += fmt.Sprintf("; %d requests (ours, receipt turns today; retries/unreceipted calls excluded)", requests)
			}
			if in.GeminiExhausted && !in.GeminiObserved.IsZero() {
				pct := 100.0
				g.UsedPct = &pct
				g.Evidence = EvidenceObserved
				g.Source += "; observed 429 exhaustion (may be transient; no daily limit or reset reported)"
			}
		}
		if !account.LimitAt.IsZero() {
			g.LimitState, g.Evidence = LimitAt, EvidenceObserved
			g.AsOf, g.Freshness = Stamp(account.LimitAt), Age(in.Now, account.LimitAt)
			g.UsedPct = nil
			g.Source = account.Source + "; Gemini API key route, separate from Antigravity; Gemini reported a usage limit; quota percentage and reset are unknown"
		}
		rows = append(rows, g)
	}
	if len(geminiAccounts) > 1 {
		g := Row{Provider: "gemini", Kind: "activity", Window: "daily", Evidence: EvidenceUnreported, AsOf: Stamp(in.GeminiObserved), Freshness: Age(in.Now, in.GeminiObserved), Source: fmt.Sprintf("Gemini API key route, separate from Antigravity; %d requests across configured profiles (ours, receipt turns today); account attribution unavailable", requests)}
		if in.ReceiptsError {
			g.Source = "receipts unavailable; aggregate request count unknown"
		}
		if in.GeminiExhausted && !in.GeminiObserved.IsZero() {
			pct := 100.0
			g.UsedPct = &pct
			g.Evidence = EvidenceObserved
			g.Source += "; observed 429 exhaustion; account attribution unavailable"
		}
		rows = append(rows, g)
	}
	// Local capacity is operator-controlled rather than a subscription meter.
	rows = append(rows,
		Row{Provider: "local", Account: agentaccount.DefaultName, Kind: "capacity", Window: "self-hosted", Evidence: EvidenceNotApplicable, Source: "local models have no subscription quota; capacity is controlled by the configured model server"},
	)
	// The transcript-derived figure is what the SUBSCRIPTION activity would
	// cost at list price. On a Max plan it is not a bill, so it is its own
	// row, never presented as API spend (the 2026-09-18 audit found it
	// labeled "anthropic api $2480 spent").
	if in.TokenCost != nil {
		rows = append(rows, Row{Provider: "claude", Kind: "estimate", Window: "7d", Evidence: EvidenceEstimated, AmountUSD: in.TokenCost, AsOf: Stamp(in.TokenCostAt), Freshness: Age(in.Now, in.TokenCostAt), Source: "list-price value of the last 7 days of claude transcripts (commandem tokens); NOT a bill on a subscription plan; cached up to 30 min"})
	}
	if in.TokenCost == nil && in.TokenCostUnavailable != "" {
		rows = append(rows, Row{Provider: "claude", Kind: "estimate", Window: "7d", Evidence: EvidenceUnavailable, Source: "estimate unavailable (" + in.TokenCostUnavailable + "); `commandem usage --fleet` refreshes it"})
	}
	// API rows only where an API key is configured: on a subscription-only
	// machine an empty "anthropic api" row is noise, not honesty.
	if in.AnthropicAPIKey {
		r := Row{Provider: "anthropic", Kind: "api", Window: "7d", Evidence: EvidenceUnreported, AsOf: Stamp(in.ReceiptsWritten), Freshness: Age(in.Now, in.ReceiptsWritten), Source: "spent (ours, receipt-metered); no balance endpoint", ConsoleURL: "https://console.anthropic.com/settings/billing"}
		if observed["anthropic"] {
			amount := spend["anthropic"]
			r.AmountUSD = &amount
			r.Evidence = EvidenceReported
		} else if !in.ReceiptsError {
			r.Source += "; no metered cost in the last 7 days"
		}
		if in.ReceiptsError {
			r.Evidence = EvidenceUnavailable
			r.Source += "; receipt history incomplete; known spend is a lower bound"
		}
		rows = append(rows, r)
	}
	if in.OpenAIAPIKey {
		r := Row{Provider: "openai", Kind: "api", Window: "7d", Evidence: EvidenceUnreported, AsOf: Stamp(in.ReceiptsWritten), Freshness: Age(in.Now, in.ReceiptsWritten), Source: "spent (ours, receipt-metered); no balance endpoint", ConsoleURL: "https://platform.openai.com/usage"}
		if observed["openai"] {
			amount := spend["openai"]
			r.AmountUSD = &amount
			r.Evidence = EvidenceReported
		} else if !in.ReceiptsError {
			r.Source += "; no metered cost in the last 7 days"
		}
		if in.ReceiptsError {
			r.Evidence = EvidenceUnavailable
			r.Source += "; receipt history incomplete; known spend is a lower bound"
		}
		rows = append(rows, r)
	}
	if in.AWSConfigured {
		rows = append(rows, Row{Provider: "aws bedrock", Kind: "credits", Window: "billing", Evidence: EvidenceUnavailable, Source: "Cost Explorer lags ~24h; credits: Billing > Credits", ConsoleURL: "https://console.aws.amazon.com/billing/home#/credits"})
		if in.AWSBudget != nil {
			rows = append(rows, AWSBudgetRows(*in.AWSBudget, in.Now)...)
		}
	}
	return rows
}
func ModTime(path string) time.Time {
	if st, err := os.Stat(path); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}
func AWSConfigured() bool {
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

func Profiles(agent string) []agentaccount.Profile {
	list := agentaccount.List
	if strings.EqualFold(strings.TrimSpace(agent), "claude") {
		// The fleet labels persisted Claude accounts, independent of the
		// provider home inherited by the process reading the report.
		list = agentaccount.StorageProfiles
	}
	profiles, err := list(agent)
	if err == nil && len(profiles) > 0 {
		return profiles
	}
	return []agentaccount.Profile{{Name: agentaccount.DefaultName}}
}

// CodexProfiles lists Codex accounts by physical storage home. The default
// account is the real default Codex home, never an inherited CODEX_HOME: when
// commandem runs inside a named account's tab, List would resolve "default" to
// that named home and the fleet would label the named account's quota as the
// default's. Launch and default-selection semantics (List, RuntimeHome) are
// unchanged; only this read-side enumeration is explicit.
// The producer is private and passed explicitly so an otherwise unreachable
// empty result can be delivered by a bounded control without a global hook.
func CodexProfiles(source func() ([]agentaccount.Profile, error)) ([]agentaccount.Profile, error) {
	profiles, err := source()
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return nil, fmt.Errorf("no profiles returned")
	}
	return profiles, nil
}

func homeKey(home string) string {
	if home == "" {
		return ""
	}
	return filepath.Clean(home)
}

// CodexReportBound reports whether a cached figure may be served for the
// account bound to home. A recorded source home must match. A figure with no
// recorded home predates provenance: it is trusted only for a named account
// (whose home is fixed by its name) and never for "default", whose home the
// old resolver took from the inherited environment.
func CodexReportBound(name, bound, recorded string) bool {
	if recorded == "" {
		return !strings.EqualFold(name, agentaccount.DefaultName)
	}
	return homeKey(recorded) == homeKey(bound)
}

func ReadCodexAccounts(parent context.Context, profiles []agentaccount.Profile) []CodexAccount {
	rows := make([]CodexAccount, len(profiles))
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, profile := range profiles {
		rows[i] = CodexAccount{Name: profile.Name, Home: profile.Home, Source: "not logged in; use the account sign-in action"}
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

// Read builds the fleet report. cacheOnly never recomputes the 7-day token
// estimate: it uses the cache when fresh (<30 min) and otherwise omits the
// estimate row (a cold recompute measured 18.9 s at load 77, 2026-11-04).
// noProbe answers from caches alone: the per-account Claude usage cache, the
// last Codex quota snapshot a probing run saved, and the estimate cache. It
// starts no provider process, runs no setup inventory and writes nothing, so
// the app can call it on a timer. With noProbe every account row says whether
// its evidence is fresh, stale or absent.
func Read(ctx context.Context, now time.Time, cacheOnly, noProbe bool, src Sources) Report {
	source := src.CodexProfiles
	if source == nil {
		source = func() ([]agentaccount.Profile, error) { return agentaccount.StorageProfiles("codex") }
	}
	if src.ClaudeUsage == nil {
		src.ClaudeUsage = func(string) *ClaudeUsage { return nil }
	}
	if src.GeminiCanary == nil {
		src.GeminiCanary = func() string { return "" }
	}
	receipts, err := agents.RecentReceiptsStrict(0)
	claudeProfiles := Profiles("claude")
	claudeAccounts := make([]ClaudeAccount, 0, len(claudeProfiles))
	for _, profile := range claudeProfiles {
		path := agents.ClaudeRealUsagePath(profile.Name)
		billing := agentaccount.ClaudeHomeBillingKind(profile.Home)
		acct := ClaudeAccount{Name: profile.Name, Written: ModTime(path), Billing: billing,
			Shape: agents.LoadWindowShape(profile.Name, now)}
		if billing != agentaccount.BillingAPICredits {
			acct.Usage = src.ClaudeUsage(profile.Name)
		}
		acct.Written = claudeEvidenceTime(acct.Usage, acct.Written)
		claudeAccounts = append(claudeAccounts, acct)
	}
	codexProfiles, profileErr := CodexProfiles(source)
	var codexAccounts []CodexAccount
	if profileErr != nil {
		// No reliable enumeration means no reliable home or quota evidence.
		// Preserve the existing row shape and do not load, probe or save quota.
		codexAccounts = []CodexAccount{{Name: agentaccount.DefaultName,
			Source: "Codex account profiles unavailable: " + profileErr.Error()}}
	} else if noProbe {
		codexAccounts = LoadCodexSnapshot(codexProfiles)
	} else {
		codexAccounts = ReadCodexAccounts(ctx, codexProfiles)
		SaveCodexSnapshot(codexAccounts, now)
	}
	geminiProfiles := Profiles("gemini")
	geminiAccounts := make([]GeminiAccount, 0, len(geminiProfiles))
	for _, profile := range geminiProfiles {
		source := "profile configured; authentication not validated"
		if profile.Name == agentaccount.DefaultName {
			// The canary runs the setup inventory, which can start a process;
			// the no-probe read keeps to the recorded observations.
			if noProbe {
				source = "credentials not checked on a cached read"
			} else if canary := src.GeminiCanary(); canary != "" {
				source = canary
			} else {
				source = "credentials configured (not validated)"
			}
		}
		geminiAccounts = append(geminiAccounts, GeminiAccount{Name: profile.Name, Source: source, LimitAt: agents.GeminiLimitAt(profile.Name)})
	}
	var antigravityAccounts []AntigravityAccount
	// Local, mtime-bounded transcript reads; no CLI is launched, so the no-probe read keeps them.
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	agyLimits := agents.AntigravityLimits()
	if profiles, err := agentaccount.StorageProfiles("antigravity"); err == nil {
		for _, p := range profiles {
			acct := AntigravityAccount{Name: p.Name, Summary: tokens.AntigravityUsage(p.Home, dayStart)}
			if l, ok := agyLimits[p.Name]; ok {
				acct.Limit = &l
			}
			if !noProbe && !cacheOnly && agents.AntigravityUsageLookupEnabled() {
				if q, err := agents.ReadAntigravityUsage(ctx, p.Home, now); err == nil {
					acct.Quota = q
				}
			}
			antigravityAccounts = append(antigravityAccounts, acct)
		}
	}
	MarkSameQuota(antigravityAccounts)
	exhausted, at := agents.GeminiQuotaObservation()
	in := Inputs{AntigravityAccounts: antigravityAccounts, Now: now, ClaudeAccounts: claudeAccounts, CodexAccounts: codexAccounts, GeminiAccounts: geminiAccounts, ReceiptsWritten: ModTime(support.Path("receipts.jsonl")), Receipts: receipts, ReceiptsError: err != nil, GeminiExhausted: exhausted, GeminiObserved: at, AWSConfigured: AWSConfigured()}
	in.TokenCost, in.TokenCostAt, in.TokenCostUnavailable = TokenEstimateMode(now, cacheOnly)
	if in.AWSConfigured {
		// Cached read never runs aws; a probing read refreshes after 1 h.
		r := AWSBudgetMode(ctx, now, noProbe || cacheOnly)
		in.AWSBudget = &r
	}
	in.AnthropicAPIKey = os.Getenv("ANTHROPIC_API_KEY") != ""
	in.OpenAIAPIKey = os.Getenv("OPENAI_API_KEY") != ""
	demotions, escalations := agents.RoleRoutingCounts(now, "")
	delegatedEdits := agents.DelegatedEdits(now)
	report := Report{Demotions: demotions, Escalations: escalations, SchemaVersion: 1, Rows: Fold(in), ByRole: FoldRoleSpend(receipts, now), DelegatedEdits: &delegatedEdits}
	report.Rows = append(report.Rows, readGrokFleetRows(ctx, noProbe, cacheOnly)...)
	if noProbe {
		report.Cache = LabelCache(report.Rows, claudeAccounts, codexAccounts, now)
	}
	return report
}

// LabelCache stamps each Claude and Codex subscription row with the state
// of the evidence behind it and returns the label for the report as a whole:
// empty when no account has cached evidence, stale when the newest evidence is
// older than CacheStaleAfter, fresh otherwise.
func LabelCache(rows []Row, claude []ClaudeAccount, codex []CodexAccount, now time.Time) *CacheInfo {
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
		if at.IsZero() || now.Sub(at) > CacheStaleAfter {
			return CacheStale
		}
		return CacheFresh
	}
	for i := range rows {
		r := &rows[i]
		if r.Kind != "subscription" || (r.Provider != "claude" && r.Provider != "codex") || r.Evidence == EvidenceNotApplicable {
			continue
		}
		key := r.Provider + "/" + r.Account
		if !present[key] {
			r.CacheState = CacheEmpty
			continue
		}
		r.CacheState = state(observed[key])
		r.Source += "; cached read, no new probe"
	}
	info := &CacheInfo{State: CacheEmpty, StaleAfterSeconds: int64(CacheStaleAfter / time.Second),
		Detail: "no account usage is cached yet; a chat turn or `commandem usage --fleet` fills it"}
	var newest time.Time
	for _, at := range observed {
		if at.After(newest) {
			newest = at
		}
	}
	if len(present) > 0 {
		info.State, info.AsOf = state(newest), Stamp(newest)
		info.Detail = "cached account usage; no provider was probed"
		if info.State == CacheStale {
			info.Detail = "cached account usage is older than 15 minutes; a chat turn or `commandem usage --fleet` refreshes it"
		}
	}
	return info
}

// The Codex quota is a live RPC with no cache of its own, so a probing fleet
// read saves what it saw and the no-probe read serves that back with its
// original check time. A failed probe keeps the account's last good report:
// the row then reads as stale by age instead of losing its number.
const CodexSnapshotVersion = 1

type CodexSnapshot struct {
	SchemaVersion int                    `json:"schema_version"`
	WrittenAt     time.Time              `json:"written_at"`
	Accounts      []CodexSnapshotAccount `json:"accounts"`
}

type CodexSnapshotAccount struct {
	Name   string                   `json:"name"`
	Report *agents.CodexQuotaReport `json:"report,omitempty"`
	// SourceHome is the Codex home Report was read from. Added after schema 1
	// shipped (additive; absent in older files, which are then not trusted for
	// the default account).
	SourceHome string `json:"source_home,omitempty"`
}

func CodexSnapshotPath() string { return support.Path("usage_fleet_codex.json") }

// ReadCodexSnapshot returns ok=false when the file must not be rewritten:
// it is stamped by a newer schema than this binary knows.
func ReadCodexSnapshot() (snapshot CodexSnapshot, ok bool) {
	b, err := os.ReadFile(CodexSnapshotPath())
	if err != nil {
		return CodexSnapshot{}, true
	}
	if json.Unmarshal(b, &snapshot) != nil {
		// A cache this verb fully regenerates: keep the bytes aside, read empty.
		_, _ = store.QuarantineCorrupt(CodexSnapshotPath())
		return CodexSnapshot{}, true
	}
	if snapshot.SchemaVersion > CodexSnapshotVersion {
		return CodexSnapshot{}, false
	}
	return snapshot, true
}

func SaveCodexSnapshot(accounts []CodexAccount, now time.Time) {
	previous, writable := ReadCodexSnapshot()
	if !writable {
		return
	}
	last := map[string]CodexSnapshotAccount{}
	for _, a := range previous.Accounts {
		last[a.Name] = a
	}
	next := CodexSnapshot{SchemaVersion: CodexSnapshotVersion, WrittenAt: now.UTC(), Accounts: []CodexSnapshotAccount{}}
	for _, a := range accounts {
		report, home := a.Report, a.Home
		if report == nil {
			// A failed probe keeps the last known figure only if it was read
			// from the home this account is bound to now.
			if prev := last[a.Name]; prev.Report != nil && CodexReportBound(a.Name, a.Home, prev.SourceHome) {
				report, home = prev.Report, a.Home
			}
		}
		if report != nil {
			next.Accounts = append(next.Accounts, CodexSnapshotAccount{Name: a.Name, Report: report, SourceHome: home})
		}
	}
	if len(next.Accounts) == 0 && len(previous.Accounts) == 0 {
		return
	}
	if b, err := json.Marshal(next); err == nil {
		_ = store.WriteAtomic(CodexSnapshotPath(), b, 0o600)
	}
}

func LoadCodexSnapshot(profiles []agentaccount.Profile) []CodexAccount {
	// The no-probe read never writes, so a corrupt file is only read as empty
	// here; the next probing run quarantines it.
	var snapshot CodexSnapshot
	if b, err := os.ReadFile(CodexSnapshotPath()); err == nil {
		if json.Unmarshal(b, &snapshot) != nil {
			snapshot = CodexSnapshot{}
		}
	}
	saved := map[string]CodexSnapshotAccount{}
	for _, a := range snapshot.Accounts {
		saved[a.Name] = a
	}
	rows := make([]CodexAccount, len(profiles))
	for i, profile := range profiles {
		rows[i] = CodexAccount{Name: profile.Name, Home: profile.Home,
			Source: "no cached Codex quota; `commandem usage --fleet` refreshes it"}
		// A figure recorded against a different home (or, for default, with no
		// recorded home) is unknown until a probing run refreshes it.
		if c, ok := saved[profile.Name]; ok && c.Report != nil {
			if CodexReportBound(profile.Name, profile.Home, c.SourceHome) {
				rows[i].Report = c.Report
			} else {
				rows[i].Source = "cached Codex quota was read from another account home; `commandem usage --fleet` refreshes it"
			}
		}
	}
	shareFreshestCodexLogin(rows)
	return rows
}

// claudeEvidenceTime is when the capture that supplied the percentage was
// taken. Callers use it for freshness and cache age so a shared capture is
// not dated by a different profile's file mtime.
func claudeEvidenceTime(usage *ClaudeUsage, written time.Time) time.Time {
	if usage == nil {
		return written
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(usage.CapturedAt))
	if err != nil || t.IsZero() {
		return written
	}
	return t
}

// shareFreshestCodexLogin copies the newest same-fingerprint snapshot onto
// every member of that login. The snapshot file stays per profile name; only
// the no-probe read shares. Unknown fingerprints never group. A group with
// no report is left empty rather than given a made-up percent.
func shareFreshestCodexLogin(rows []CodexAccount) {
	groups := map[string][]int{}
	for i := range rows {
		fp, ok := agentaccount.Fingerprint("codex", rows[i].Home)
		if !ok {
			continue
		}
		groups[fp] = append(groups[fp], i)
	}
	for _, idxs := range groups {
		if len(idxs) < 2 {
			continue
		}
		best := -1
		for _, i := range idxs {
			report := rows[i].Report
			if report == nil {
				continue
			}
			if best < 0 || report.CheckedAt.After(rows[best].Report.CheckedAt) {
				best = i
			}
		}
		if best < 0 {
			continue
		}
		for _, i := range idxs {
			copied := *rows[best].Report
			copied.Account = rows[i].Name
			rows[i].Report = &copied
		}
	}
}

// TokenEstimate is the 7-day list-price estimate from every project's
// claude transcripts. tokens.Build parses every transcript across every
// registered repo and measured 5.2 s on the owner's machine (2026-09-18
// audit); the Home widget shells `usage --fleet` on its slow tick (every
// 20-80 s), so an uncached call would spend more CPU than the agents it
// reports on. Cached under the support dir for TokenCacheTTL; the row's
// as_of stamp is the cache time, so the number is never presented as fresher
// than it is. `usage --fleet --refresh-estimate` bypasses the cache.
const TokenCacheTTL = 30 * time.Minute

type TokenCache struct {
	ComputedAt time.Time `json:"computed_at"`
	CostUSD    float64   `json:"cost_usd"`
	Turns      int       `json:"turns"`
}

var TokenCacheRefresh = false

func TokenEstimate(now time.Time) (*float64, time.Time) {
	v, at, _ := TokenEstimateMode(now, false)
	return v, at
}

// TokenEstimateMode: cacheOnly returns (nil, zero) instead of recomputing
// when the cache is missing or stale, so no estimate is ever shown unlabeled.
func TokenEstimateMode(now time.Time, cacheOnly bool) (*float64, time.Time, string) {
	path := support.Path("usage_fleet_tokens.json")
	stale := ""
	if !TokenCacheRefresh {
		if b, err := os.ReadFile(path); err == nil {
			var c TokenCache
			if json.Unmarshal(b, &c) == nil {
				if now.Sub(c.ComputedAt) < TokenCacheTTL {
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
	c := TokenCache{ComputedAt: now, CostUSD: rep.Total.CostUSD, Turns: rep.Total.Turns}
	if b, err := json.Marshal(c); err == nil {
		_ = store.WriteAtomic(path, b, 0o600)
	}
	if rep.Total.Turns == 0 {
		return nil, now, ""
	}
	v := rep.Total.CostUSD
	return &v, now, ""
}

type RoleSpend struct {
	Role    string  `json:"role"`
	CostUSD float64 `json:"cost_usd"`
}

// Legacy unlabeled receipts remain unassigned; no invented role attribution.
func FoldRoleSpend(receipts []agents.Receipt, now time.Time) []RoleSpend {
	sums := map[string]float64{}
	for _, r := range receipts {
		if r.Role == "" || r.FinishedAt.Before(now.AddDate(0, 0, -7)) || r.FinishedAt.After(now) {
			continue
		}
		sums[r.Role] += r.CostUSD
	}
	rows := make([]RoleSpend, 0, len(sums))
	for role, cost := range sums {
		rows = append(rows, RoleSpend{role, cost})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Role < rows[j].Role })
	return rows
}
