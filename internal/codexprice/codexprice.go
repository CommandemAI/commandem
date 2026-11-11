// Package codexprice estimates a Codex run's dollar cost from its reported
// tokens. Codex on a ChatGPT subscription reports tokens but no cost, so this
// is a LIST-PRICE ESTIMATE for display only. It must never feed a budget cap:
// caps stay refused for Codex and Codex cost stays "unreported" for them.
package codexprice

import (
	"fmt"
	"strings"
)

// Price is USD per million tokens, Standard tier, short context (<=272K input).
type Price struct {
	InputPerM, CachedInputPerM, OutputPerM float64
	SourceURL, AsOf                        string
}

const (
	pricingURL = "https://developers.openai.com/api/docs/pricing"
	asOf       = "2026-11-10"
)

// Table is the single price table. A model whose price is not on the official
// page is deliberately absent (gpt-5-codex was not listed on 2026-11-10).
var Table = map[string]Price{
	"gpt-6.1-sol":   {2.00, 0.10, 10.00, pricingURL, asOf},
	"gpt-6-sol":     {2.00, 0.20, 10.00, pricingURL, asOf},
	"gpt-6-astra":   {10.00, 1.00, 50.00, pricingURL, asOf},
	"gpt-5.6-luna":  {0.20, 0.02, 1.20, pricingURL, asOf},
	"gpt-5.6-sol":   {4.00, 0.40, 20.00, pricingURL, asOf},
	"gpt-5.6-terra": {2.00, 0.20, 12.00, pricingURL, asOf},
	"gpt-5.5":       {5.00, 0.50, 30.00, pricingURL, asOf},
}

const (
	StateEstimated    = "estimated"
	StateUnknownModel = "unknown_model"
	StateNoTokens     = "no_tokens"
	StateNoSplit      = "cache_split_unknown"
)

// Result is the additive wire shape (est_cost_usd / est_basis / est_state).
type Result struct {
	USD   *float64 `json:"est_cost_usd,omitempty"`
	Basis string   `json:"est_basis,omitempty"`
	State string   `json:"est_state,omitempty"`
}

// Estimate prices a Codex run from receipt fields. in is the provider's
// input_tokens, which INCLUDES cached input; cachedRead is the recorded
// cached-input count, or nil when the receipt predates the split. Without the
// split there is NO estimate: receipts here are ~97% cache reads, so pricing
// all input as uncached would overstate cost 10-20x, which is worse than
// saying nothing. Fresh input is in - cachedRead, subtracted exactly once.
// actualModel (when Codex reported it) wins over the requested model; the
// basis says which was used. Reasoning tokens are part of out, charged once.
// Unknown model or no tokens yields a nil USD, never zero.
func Estimate(agent, model, actualModel string, in int64, cachedRead *int64, out int64) Result {
	if !strings.EqualFold(strings.TrimSpace(agent), "codex") {
		return Result{}
	}
	if in <= 0 && out <= 0 {
		return Result{State: StateNoTokens, Basis: "no tokens were reported"}
	}
	which, id := "REQUESTED", strings.ToLower(strings.TrimSpace(model))
	if a := strings.ToLower(strings.TrimSpace(actualModel)); a != "" {
		which, id = "ACTUAL", a
	}
	p, ok := Table[id]
	if !ok {
		return Result{State: StateUnknownModel, Basis: "model price unknown"}
	}
	if cachedRead == nil || *cachedRead < 0 || *cachedRead > in {
		return Result{State: StateNoSplit, Basis: "the receipt records no consistent cached-input split, and pricing all input uncached would overstate cost many times over"}
	}
	r := EstimateUsage(id, in-*cachedRead, *cachedRead, 0, out)
	r.Basis = fmt.Sprintf("priced at the %s model %s", which, id)
	if which == "REQUESTED" {
		r.Basis += " (the receipt does not record the model that actually ran)"
	}
	r.Basis += fmt.Sprintf("; list price as of %s (%s); input_tokens includes cached input, so fresh = input - cached once; cached input at the cached rate; reasoning tokens are part of output_tokens and are not charged twice", p.AsOf, p.SourceURL)
	return r
}

// Label is the human wording used by every surface.
func (r Result) Label() string {
	switch {
	case r.USD != nil:
		return fmt.Sprintf("about $%.2f at list price (estimate)", *r.USD)
	case r.State == StateNoTokens:
		return "no estimate (no tokens reported)"
	case r.State == StateNoSplit:
		return "no estimate (cache split not recorded)"
	default:
		return "no estimate (model price unknown)"
	}
}

// EstimateUsage prices a usage record that already separates its buckets, as
// the Codex archive parser does (internal/tokens normalized(): Fresh is input
// MINUS cached and cache writes already). Fresh is therefore NOT reduced again
// here. Output includes reasoning tokens (a subset of output_tokens); there is
// deliberately no separate reasoning parameter, so they cannot be charged
// twice. Cache writes are priced as fresh input (no separate list price is
// recorded in Table).
func EstimateUsage(model string, fresh, cachedRead, cacheWrite, out int64) Result {
	if fresh+cachedRead+cacheWrite <= 0 && out <= 0 {
		return Result{State: StateNoTokens, Basis: "no tokens were reported"}
	}
	id := strings.ToLower(strings.TrimSpace(model))
	p, ok := Table[id]
	if !ok {
		return Result{State: StateUnknownModel, Basis: "model price unknown"}
	}
	usd := float64(fresh+cacheWrite)/1e6*p.InputPerM + float64(cachedRead)/1e6*p.CachedInputPerM + float64(out)/1e6*p.OutputPerM
	return Result{USD: &usd, State: StateEstimated,
		Basis: fmt.Sprintf("list price %s as of %s (%s); cached input at the cached rate, reasoning inside output", id, p.AsOf, p.SourceURL)}
}
