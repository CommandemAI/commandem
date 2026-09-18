package main

// Fleet reads local evidence only: no probe, quota RPC, credential lookup over
// the network, or auto-refresh. Missing evidence is null, never zero headroom.
import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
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
	SchemaVersion int             `json:"schema_version"`
	Rows          []fleetUsageRow `json:"rows"`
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
	for _, p := range []string{"anthropic", "openai"} {
		r := fleetUsageRow{Provider: p, Kind: "api", Window: "7d", AsOf: fleetStamp(in.ReceiptsWritten), Freshness: fleetAge(in.Now, in.ReceiptsWritten), Source: "spent (ours); no balance endpoint; receipt costs, billing mode unknown (may include subscription equivalents)"}
		if observed[p] {
			amount := spend[p]
			r.AmountUSD = &amount
		}
		if p == "anthropic" {
			r.ConsoleURL = "https://console.anthropic.com/settings/billing"
			if in.TokenCost != nil {
				// Transcript totals already include receipted sessions. Never add both.
				r.AsOf = fleetStamp(in.Now)
				r.Freshness = nil
				r.AmountUSD = in.TokenCost
				r.Source = "spent (ours); no balance endpoint; tokens list-price estimate, includes subscription activity; not added to overlapping receipts"
			}
		} else {
			r.ConsoleURL = "https://platform.openai.com/usage"
		}
		if r.AmountUSD == nil {
			r.Source += "; no metered cost available"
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
	if configs, e := registry.Load(); e == nil {
		var projects []tokens.Project
		for _, c := range configs {
			projects = append(projects, tokens.Project{Name: c.Name, WorkingDir: c.WorkingDir})
		}
		rep := tokens.Build(projects, now.AddDate(0, 0, -7))
		if rep.Total.Turns > 0 {
			in.TokenCost = &rep.Total.CostUSD
		}
	}
	return fleetUsageReport{SchemaVersion: 1, Rows: foldFleetUsage(in)}
}
func printFleetUsage(rep fleetUsageReport, now time.Time) {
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
