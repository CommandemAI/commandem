package usagefleet

// AWS Budget evidence for `commandem usage`. The owner's gross-usage budget
// (name prefix "commandem") is read through the `aws` CLI, never an SDK, and
// cached in the support dir because Budgets data lags by hours. No render path
// and no `--cached` read ever runs the CLI.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// AWSBudgetTTL is how long a fetched reading is served without calling aws.
	AWSBudgetTTL = time.Hour
	// AWSBudgetTimeout bounds each aws CLI call.
	AWSBudgetTimeout = 15 * time.Second
	// AWSBudgetPrefix selects which budgets are ours.
	AWSBudgetPrefix = "commandem"
)

// AWSBudget is one budget's month-to-date figures in USD. Forecast is nil when
// AWS has not produced one yet (never zero).
type AWSBudget struct {
	Name     string   `json:"name"`
	Limit    float64  `json:"limit_usd"`
	Actual   float64  `json:"actual_usd"`
	Forecast *float64 `json:"forecast_usd,omitempty"`
	Unit     string   `json:"unit,omitempty"`
}

// AWSBudgetReading is the cached evidence. Unavailable holds the reason when
// the fetch failed; Budgets is then empty.
type AWSBudgetReading struct {
	FetchedAt   time.Time   `json:"fetched_at"`
	Budgets     []AWSBudget `json:"budgets,omitempty"`
	Unavailable string      `json:"unavailable,omitempty"`
}

func awsBudgetPath() string { return support.Path("usage_fleet_aws_budget.json") }

// awsRun is the exec seam: it returns stdout of `aws <args>` within the timeout.
var awsRun = func(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, AWSBudgetTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "aws", args...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("timed out after %s", AWSBudgetTimeout)
	}
	return out, err
}

// ParseAWSBudgets folds a describe-budgets response into our budgets. Only
// names starting with the prefix are kept.
func ParseAWSBudgets(b []byte) ([]AWSBudget, error) {
	var resp struct {
		Budgets []struct {
			BudgetName  string `json:"BudgetName"`
			BudgetLimit struct {
				Amount string `json:"Amount"`
				Unit   string `json:"Unit"`
			} `json:"BudgetLimit"`
			CalculatedSpend struct {
				ActualSpend struct {
					Amount string `json:"Amount"`
				} `json:"ActualSpend"`
				ForecastedSpend *struct {
					Amount string `json:"Amount"`
				} `json:"ForecastedSpend"`
			} `json:"CalculatedSpend"`
		} `json:"Budgets"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		return nil, fmt.Errorf("unreadable describe-budgets output")
	}
	var out []AWSBudget
	for _, x := range resp.Budgets {
		if !strings.HasPrefix(x.BudgetName, AWSBudgetPrefix) {
			continue
		}
		var limit, actual float64
		if _, err := fmt.Sscanf(x.BudgetLimit.Amount, "%f", &limit); err != nil {
			continue
		}
		if _, err := fmt.Sscanf(x.CalculatedSpend.ActualSpend.Amount, "%f", &actual); err != nil {
			continue
		}
		bud := AWSBudget{Name: x.BudgetName, Limit: limit, Actual: actual, Unit: x.BudgetLimit.Unit}
		if f := x.CalculatedSpend.ForecastedSpend; f != nil {
			var v float64
			if _, err := fmt.Sscanf(f.Amount, "%f", &v); err == nil {
				bud.Forecast = &v
			}
		}
		out = append(out, bud)
	}
	return out, nil
}

func fetchAWSBudgets(ctx context.Context, now time.Time) AWSBudgetReading {
	r := AWSBudgetReading{FetchedAt: now}
	if _, err := exec.LookPath("aws"); err != nil {
		r.Unavailable = "aws CLI not installed"
		return r
	}
	idOut, err := awsRun(ctx, "sts", "get-caller-identity", "--query", "Account", "--output", "text")
	acct := strings.TrimSpace(string(idOut))
	if err != nil || acct == "" {
		r.Unavailable = "aws CLI not authenticated or timed out (" + awsReason(err) + ")"
		return r
	}
	out, err := awsRun(ctx, "budgets", "describe-budgets", "--account-id", acct, "--output", "json")
	if err != nil {
		r.Unavailable = "describe-budgets failed (" + awsReason(err) + ")"
		return r
	}
	budgets, err := ParseAWSBudgets(out)
	if err != nil {
		r.Unavailable = err.Error()
		return r
	}
	if len(budgets) == 0 {
		r.Unavailable = "no budget named " + AWSBudgetPrefix + "* found"
		return r
	}
	r.Budgets = budgets
	return r
}

// awsReason names the failure class without echoing CLI stderr, which can carry
// account ids or emails.
func awsReason(err error) string {
	if err == nil {
		return "no output"
	}
	if strings.Contains(err.Error(), "timed out") {
		return "timeout"
	}
	return "command failed"
}

// AWSBudgetMode returns the budget reading. cacheOnly never runs aws: a missing
// or expired cache comes back as an unavailable reading that says so (an
// expired cache's figures are kept, labeled by their age). Otherwise a cache
// younger than AWSBudgetTTL is served and an older one is refetched.
func AWSBudgetMode(ctx context.Context, now time.Time, cacheOnly bool) AWSBudgetReading {
	path := awsBudgetPath()
	var cached *AWSBudgetReading
	if b, err := os.ReadFile(path); err == nil {
		var c AWSBudgetReading
		if json.Unmarshal(b, &c) == nil && !c.FetchedAt.IsZero() {
			cached = &c
		}
	}
	if cached != nil && now.Sub(cached.FetchedAt) < AWSBudgetTTL && cached.Unavailable == "" {
		return *cached
	}
	if cacheOnly {
		if cached != nil {
			return *cached
		}
		return AWSBudgetReading{Unavailable: "not fetched yet; `commandem usage --fleet` refreshes it"}
	}
	r := fetchAWSBudgets(ctx, now)
	if b, err := json.Marshal(r); err == nil {
		_ = store.WriteAtomic(path, b, 0o600)
	}
	return r
}

// AWSBudgetRows renders the reading as rows. A failed fetch is an unavailable
// row with its reason, never a zero amount.
func AWSBudgetRows(r AWSBudgetReading, now time.Time) []Row {
	console := "https://console.aws.amazon.com/billing/home#/budgets"
	if len(r.Budgets) == 0 {
		src := r.Unavailable
		if src == "" {
			src = "no budget data"
		}
		return []Row{{Provider: "aws", Kind: "budget", Window: "month", Evidence: EvidenceUnavailable, AsOf: Stamp(r.FetchedAt), Freshness: Age(now, r.FetchedAt), Source: "AWS budget unavailable: " + src, ConsoleURL: console}}
	}
	var rows []Row
	for _, b := range r.Budgets {
		actual := b.Actual
		pct := 0.0
		if b.Limit > 0 {
			pct = b.Actual / b.Limit * 100
		}
		src := fmt.Sprintf("%s: $%.2f month to date of $%.2f limit", b.Name, b.Actual, b.Limit)
		if b.Forecast != nil {
			src += fmt.Sprintf("; forecast $%.2f", *b.Forecast)
		} else {
			src += "; no forecast yet"
		}
		src += "; Budgets data lags hours; cached up to 1 h"
		row := Row{Provider: "aws", Account: b.Name, Kind: "budget", Window: "month", Evidence: EvidenceReported, AmountUSD: &actual, AsOf: Stamp(r.FetchedAt), Freshness: Age(now, r.FetchedAt), Source: src, ConsoleURL: console}
		if b.Limit > 0 {
			row.UsedPct = &pct
		}
		rows = append(rows, row)
	}
	return rows
}
