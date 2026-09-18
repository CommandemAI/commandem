package main

// Fleet reads local evidence only: no probe, quota RPC, credential lookup over
// the network, or auto-refresh. Missing evidence is null, never zero headroom.
import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
)

type fleetUsageRow struct {
	Provider   string   `json:"provider"`
	Kind       string   `json:"kind"`
	Window     string   `json:"window"`
	UsedPct    *float64 `json:"used_pct"`
	AmountUSD  *float64 `json:"amount_usd"`
	ResetsAt   string   `json:"resets_at,omitempty"`
	AsOf       string   `json:"as_of,omitempty"`
	Freshness  *int64   `json:"freshness"`
	Source     string   `json:"source"`
	ConsoleURL string   `json:"console_url,omitempty"`
}
type fleetUsageReport struct {
	Demotions      int             `json:"demotions"`
	Escalations    int             `json:"escalations"`
	DelegatedEdits *int            `json:"delegated_edits,omitempty"`
	ByRole         []roleSpend     `json:"by_role,omitempty"`
	SchemaVersion  int             `json:"schema_version"`
	Rows           []fleetUsageRow `json:"rows"`
}
type fleetUsageInputs struct {
	Now                            time.Time
	Claude                         *claudeRealUsage
	ClaudeWritten, ReceiptsWritten time.Time
	CodexAuth, GeminiAuth          string
	GeminiExhausted                bool
	GeminiObserved                 time.Time
	Receipts                       []agents.Receipt
	ReceiptsError                  bool
	TokenCost                      *float64
	TokenCostAt                    time.Time
	AnthropicAPIKey, OpenAIAPIKey  bool
	AWSConfigured                  bool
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
func foldFleetUsage(in fleetUsageInputs) []fleetUsageRow {
	rows := []fleetUsageRow{}
	for _, window := range []string{"5h", "7d"} {
		r := fleetUsageRow{Provider: "claude", Kind: "subscription", Window: window, Source: "claude_usage.json; no current window captured"}
		if in.Claude != nil {
			w := in.Claude.FiveHour
			if window == "7d" {
				w = in.Claude.SevenDay
			}
			r.AsOf = in.Claude.CapturedAt
			r.Freshness = fleetAge(in.Now, in.ClaudeWritten)
			if w != nil && (w.ResetsAt == 0 || w.ResetsAt > in.Now.Unix()) {
				pct := w.UsedPercentage
				r.UsedPct = &pct
				r.Source = "claude_usage.json; live per-turn capture, not a new probe"
				if w.ResetsAt > 0 {
					r.ResetsAt = fleetStamp(time.Unix(w.ResetsAt, 0))
				}
			}
		}
		rows = append(rows, r)
	}
	// codexAgent.MapEvent exposes turn token counts, not subscription limits;
	// internal/sources/codex reads session history, not an account quota cache.
	rows = append(rows, fleetUsageRow{Provider: "codex", Kind: "subscription", Window: "plan", Source: "not reported by codex; " + in.CodexAuth})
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
	g := fleetUsageRow{Provider: "gemini", Kind: "subscription", Window: "daily", AsOf: fleetStamp(in.GeminiObserved), Freshness: fleetAge(in.Now, in.GeminiObserved), Source: fmt.Sprintf("%s; %d requests (ours, receipt turns today; retries/unreceipted calls excluded); quota not reported", in.GeminiAuth, requests)}
	if in.ReceiptsError {
		g.Source = in.GeminiAuth + "; receipts unavailable; request count unknown"
	}
	if in.GeminiExhausted && !in.GeminiObserved.IsZero() {
		pct := 100.0
		g.UsedPct = &pct
		g.Source += "; observed 429 exhaustion (may be transient; no daily limit or reset reported)"
	}
	rows = append(rows, g)
	// The transcript-derived figure is what the SUBSCRIPTION activity would
	// cost at list price. On a Max plan it is not a bill, so it is its own
	// row, never presented as API spend (the 2026-09-18 audit found it
	// labeled "anthropic api $2480 spent").
	if in.TokenCost != nil {
		rows = append(rows, fleetUsageRow{Provider: "claude", Kind: "estimate", Window: "7d", AmountUSD: in.TokenCost, AsOf: fleetStamp(in.TokenCostAt), Freshness: fleetAge(in.Now, in.TokenCostAt), Source: "list-price value of the last 7 days of claude transcripts (commandem tokens); NOT a bill on a subscription plan; cached up to 30 min"})
	}
	// API rows only where an API key is configured: on a subscription-only
	// machine an empty "anthropic api" row is noise, not honesty.
	if in.AnthropicAPIKey {
		r := fleetUsageRow{Provider: "anthropic", Kind: "api", Window: "7d", AsOf: fleetStamp(in.ReceiptsWritten), Freshness: fleetAge(in.Now, in.ReceiptsWritten), Source: "spent (ours, receipt-metered); no balance endpoint", ConsoleURL: "https://console.anthropic.com/settings/billing"}
		if observed["anthropic"] {
			amount := spend["anthropic"]
			r.AmountUSD = &amount
		} else {
			r.Source += "; no metered cost in the last 7 days"
		}
		rows = append(rows, r)
	}
	if in.OpenAIAPIKey {
		r := fleetUsageRow{Provider: "openai", Kind: "api", Window: "7d", AsOf: fleetStamp(in.ReceiptsWritten), Freshness: fleetAge(in.Now, in.ReceiptsWritten), Source: "spent (ours, receipt-metered); no balance endpoint", ConsoleURL: "https://platform.openai.com/usage"}
		if observed["openai"] {
			amount := spend["openai"]
			r.AmountUSD = &amount
		} else {
			r.Source += "; no metered cost in the last 7 days"
		}
		rows = append(rows, r)
	}
	if in.AWSConfigured {
		rows = append(rows, fleetUsageRow{Provider: "aws bedrock", Kind: "credits", Window: "billing", Source: "Cost Explorer lags ~24h; credits: Billing > Credits", ConsoleURL: "https://console.aws.amazon.com/billing/home#/credits"})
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
func readFleetUsage(now time.Time) fleetUsageReport {
	receipts, err := agents.RecentReceipts(0)
	codexAuth := cliCanary("codex")
	if codexAuth == "" {
		codexAuth = "auth file present (not validated)"
	}
	geminiAuth := cliCanary("gemini")
	if geminiAuth == "" {
		geminiAuth = "API key configured (not validated)"
	}
	exhausted, at := agents.GeminiQuotaObservation()
	in := fleetUsageInputs{Now: now, Claude: loadClaudeRealUsage(), ClaudeWritten: fleetModTime(claudeUsageCachePath()), ReceiptsWritten: fleetModTime(support.Path("receipts.jsonl")), Receipts: receipts, ReceiptsError: err != nil, CodexAuth: codexAuth, GeminiAuth: geminiAuth, GeminiExhausted: exhausted, GeminiObserved: at, AWSConfigured: fleetAWSConfigured()}
	in.TokenCost, in.TokenCostAt = fleetTokenEstimate(now)
	in.AnthropicAPIKey = os.Getenv("ANTHROPIC_API_KEY") != ""
	in.OpenAIAPIKey = os.Getenv("OPENAI_API_KEY") != ""
	demotions, escalations := agents.RoleRoutingCounts(now, "")
	delegatedEdits := agents.DelegatedEdits(now)
	return fleetUsageReport{Demotions: demotions, Escalations: escalations, SchemaVersion: 1, Rows: foldFleetUsage(in), ByRole: foldRoleSpend(receipts, now), DelegatedEdits: &delegatedEdits}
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
	path := support.Path("usage_fleet_tokens.json")
	if !fleetTokenCacheRefresh {
		if b, err := os.ReadFile(path); err == nil {
			var c fleetTokenCache
			if json.Unmarshal(b, &c) == nil && now.Sub(c.ComputedAt) < fleetTokenCacheTTL {
				if c.Turns == 0 {
					return nil, c.ComputedAt
				}
				v := c.CostUSD
				return &v, c.ComputedAt
			}
		}
	}
	configs, err := registry.Load()
	if err != nil {
		return nil, time.Time{}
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
		return nil, now
	}
	v := rep.Total.CostUSD
	return &v, now
}
func printFleetUsage(rep fleetUsageReport, now time.Time) {
	for _, r := range rep.ByRole {
		fmt.Printf("role=%s 7d $%.2f (reported receipts)\n", r.Role, r.CostUSD)
	}
	for _, r := range rep.Rows {
		value := "unknown"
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
		fmt.Printf("%-12s %-12s %-7s %-19s %-23s %s | %s\n", r.Provider, r.Kind, r.Window, value, reset, freshness, r.Source)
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
