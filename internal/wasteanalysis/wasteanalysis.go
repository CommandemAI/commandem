// Package wasteanalysis is the usage WASTE-DETECTION layer: it reads the
// per-session token analysis that internal/tokens already produces and flags
// sessions whose spend looks wasteful against commandem's OWN existing routing
// policy -- it invents no new heuristic.
//
// Detector #1 (model-tier overspend): a session's ACTUAL Claude model family
// (Opus/Sonnet/Haiku, the dominant family tokens.Build already computes) is
// compared against the family that commandem's complexity-aware router WOULD
// have picked for that session's task. The task is inferred from the session's
// own opening user message (the redacted title tokens.Build already carries as
// Row.Label), scored by the shipped, deterministic llm.EstimateComplexity ->
// QualityForTier policy. When the family actually used OUTRANKS the warranted
// one, the session is flagged, with an estimate of how much cheaper the
// warranted tier would have been.
//
// Detector #2 (low cache-hit rate, cachehitrate.go): a session's ACTUAL prompt-
// cache hit rate (tokens.Row.CacheHitRate, already computed) is compared
// against a derived ideal for a session with that many turns. A session that
// falls well below its own ideal is flagged -- a signal distinct from detector
// #1 (a session can be on the right model tier and still burn money re-sending
// context that should have been served from cache).
//
// Both are a CLAIM about waste, so each is held to the project's measured-not-
// asserted bar: a labelled corpus scores the real detector and gates its
// accuracy before it ships (see accuracy.go / cache_accuracy.go and
// the waste detector accuracy note (internal) / the cache hit rate detector accuracy note (internal)).
// Both are OBSERVATION ONLY -- neither ever writes, spends, or auto-acts.
//
// HONEST LIMITS, stated so a reader grades the output correctly:
//   - The task text is only the session's FIRST user message. A session that
//     opens trivially but becomes a deep multi-file refactor is a false
//     positive by construction. (The common AUTO-GENERATED openers -- a session
//     resume banner, a local-command caveat, a system/tool preamble -- are
//     detected and ABSTAINED on by looksLikeNonTask, since they describe no
//     task; they dominated the first real run before the guard.)
//   - llm.EstimateComplexity is coarse and biased cheap (see
//     the router accuracy note (internal)). Where it UNDER-rates a genuinely hard task,
//     this detector will FALSELY flag a justified Opus session. That shared
//     bias is the detector's main false-positive mechanism.
//   - The dominant-family label can hide a session that used an expensive
//     model for only a few turns.
//
// So a finding is a lead to review, not a verdict -- which is exactly why the
// surface is read-only.
package wasteanalysis

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/tokens"
)

// Kind enumerates the waste classes this package detects. Detector #1
// (below) compares model TIER against task complexity; detector #2
// (KindLowCacheHitRate, cachehitrate.go, Mission 673.6) compares a session's
// prompt-cache hit rate against a turn-count-derived ideal. Both share this
// Finding shape, Confidence discipline, and the measured-corpus gate.
const KindModelTierOverspend = "model_tier_overspend"

// Confidence grades how strong the tier-mismatch SIGNAL is -- NOT how certain
// the spend was truly wasteful. It is keyed to the size of the tier gap: a
// session two tiers above the warranted one (Opus on a task scored trivial) is
// a louder signal than one tier above (Sonnet on the same task). The honest
// caveats in the package doc apply to every confidence level equally.
type Confidence string

const (
	ConfidenceHigh   Confidence = "high"   // actual family is 2+ tiers above the warranted one
	ConfidenceMedium Confidence = "medium" // actual family is exactly 1 tier above
)

// Finding is one detected waste signal for a single session. Its shape mirrors
// the Finding types in internal/health and internal/vulnscan: identity, a short
// kind, a confidence/severity tier, an explanation, and the evidence numbers.
// Fields below the dashed line are detector-specific: a model-tier-overspend
// Finding (Kind == KindModelTierOverspend) populates ExpectedModel/
// ComplexityTier/QualityBand and leaves the cache fields zero; a
// low-cache-hit-rate Finding (Kind == KindLowCacheHitRate, cachehitrate.go)
// populates CacheHitRate/ExpectedCacheHitRate and leaves those three zero. A
// consumer should branch on Kind before reading detector-specific fields.
type Finding struct {
	Kind            string     `json:"kind"`
	SessionKey      string     `json:"session_key"` // tokens.Row.Key (project[:profile]:session-id)
	Project         string     `json:"project"`
	Label           string     `json:"label"` // the redacted task text (session title)
	ActualModel     string     `json:"actual_model"`
	Confidence      Confidence `json:"confidence"`
	Turns           int        `json:"turns"`
	ActualCostUSD   float64    `json:"actual_cost_usd"`   // the session's estimated cost at its real model rates
	ExpectedCostUSD float64    `json:"expected_cost_usd"` // the same token usage repriced at the warranted family/rate
	WastedUSD       float64    `json:"wasted_usd"`        // actual - expected (directional estimate, >= 0)
	Explanation     string     `json:"explanation"`
	// --- detector #1 (model-tier overspend) only ---
	ExpectedModel  string `json:"expected_model,omitempty"`
	ComplexityTier string `json:"complexity_tier,omitempty"` // llm.EstimateComplexity tier
	QualityBand    string `json:"quality_band,omitempty"`    // llm.QualityForTier band
	// --- detector #2 (low cache-hit rate) only ---
	CacheHitRate         float64 `json:"cache_hit_rate,omitempty"`          // tokens.Row.CacheHitRate() actually achieved
	ExpectedCacheHitRate float64 `json:"expected_cache_hit_rate,omitempty"` // the floor it fell below
}

// minTaskWords is the floor on how much opening text a session must carry before
// its complexity is judged. A bare session-id stub (tokens.Build's fallback
// label when a session has no title) is a single token and is skipped: we must
// not guess a complexity for a session whose task we cannot read. A genuine
// one-word task is also skipped -- a deliberate precision-over-recall choice,
// since one word carries almost no complexity signal.
const minTaskWords = 2

// systemTagRE matches an opening that is an XML/pseudo-tag system or tool
// preamble (e.g. <browser_instruction>, <system-reminder>, <command-name>),
// not a user-authored task.
var systemTagRE = regexp.MustCompile(`^<[a-z][\w-]*[ >\n]`)

// nonTaskPrefixes are opening-text markers of an AUTO-GENERATED, non-task first
// message. A resumed/compacted claude session's "first user message" is often
// its continuation banner, and claude injects local-command caveats -- none of
// which describe the task, so EstimateComplexity scores them "trivial" and the
// detector would flag the (often long, genuinely complex) session as Opus
// overspend. This dominated the first real run (600+ findings were
// "CONTINUING FROM PREVIOUS SESSION ..."). We cannot judge a task from a banner,
// so the detector ABSTAINS -- the same rationale as the bare-id-stub guard.
var nonTaskPrefixes = []string{
	"--- continuing from previous session",
	"caveat: the messages below were generated by the user while running local commands",
	"## cross-project lessons (commandem memory)", // the autopilot --seed memory block (internal/ctxeval), not the task
}

// looksLikeNonTask reports whether a label is an auto-generated, non-task opener
// (a session resume banner, a local-command caveat, or a system/tool preamble)
// that carries no judgeable task complexity.
func looksLikeNonTask(label string) bool {
	l := strings.ToLower(strings.TrimSpace(label))
	for _, p := range nonTaskPrefixes {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return systemTagRE.MatchString(l)
}

// claudeFamilyRank orders the Claude model families on the same cheap<->strong
// axis the router and pricing table already encode (Haiku cheapest, Opus
// strongest). 0 means "not rankable on this axis" -- a non-Claude or unknown
// ("Other") family, which the detector cannot judge and therefore skips.
func claudeFamilyRank(family string) int {
	switch family {
	case "Haiku":
		return 1
	case "Sonnet":
		return 2
	case "Opus":
		return 3
	default:
		return 0
	}
}

// familyForQuality maps a router quality band to the Claude family the router's
// policy prefers at that band. This is the SAME low->cheap / medium->balanced /
// high->strong correspondence that llm.claudeProvider's tier costs and Route's
// cost-first / balanced / quality-first ordering already encode (and that
// `commandem suggest --reply` relies on when it sends a short tap-reply to
// Haiku rather than Opus) -- it is read off the existing policy, not invented.
func familyForQuality(quality string) string {
	switch strings.ToLower(quality) {
	case "low":
		return "Haiku"
	case "medium":
		return "Sonnet"
	default: // "high"
		return "Opus"
	}
}

// Analyze scans a token Report's per-session rows and returns every detector's
// findings (model-tier overspend + low cache-hit rate), most-wasteful first. A
// single session can appear twice, once per Kind, if it trips both signals.
// Pure and deterministic: it calls no model and touches no network
// (llm.EstimateComplexity is a free NLP scorer and tokens.Cost is arithmetic).
// Driving the real tokens.Report through here is also how each detector's
// accuracy benchmark exercises the shipped decision path.
func Analyze(rep tokens.Report) []Finding {
	var findings []Finding
	for _, row := range rep.BySession {
		if f, ok := evaluateSession(row); ok {
			findings = append(findings, f)
		}
		if f, ok := evaluateCacheHitRate(row); ok {
			findings = append(findings, f)
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].WastedUSD != findings[j].WastedUSD {
			return findings[i].WastedUSD > findings[j].WastedUSD
		}
		return findings[i].SessionKey < findings[j].SessionKey
	})
	return findings
}

// evaluateSession is the per-session decision, isolated so the accuracy corpus
// can drive the exact production path. It returns a Finding only when the
// session's actual family OUTRANKS the family its task complexity warranted.
func evaluateSession(row tokens.Row) (Finding, bool) {
	actualRank := claudeFamilyRank(row.Model)
	if actualRank == 0 {
		return Finding{}, false // non-Claude / unknown family: not rankable
	}
	label := strings.TrimSpace(row.Label)
	if len(strings.Fields(label)) < minTaskWords {
		return Finding{}, false // too little task text to judge (e.g. a bare id stub)
	}
	if looksLikeNonTask(label) {
		return Finding{}, false // an auto-generated banner/preamble, not a task: abstain
	}

	c := llm.EstimateComplexity(label)
	quality := llm.QualityForTier(c.Tier)
	expected := familyForQuality(quality)
	expectedRank := claudeFamilyRank(expected)

	if actualRank <= expectedRank {
		return Finding{}, false // matched or UNDERSPENT -- waste is overspend only
	}

	expectedCost := tokens.Cost(row.Usage, expected)
	wasted := row.CostUSD - expectedCost
	if wasted < 0 {
		wasted = 0 // a mixed-model session can make the repriced estimate exceed actual
	}

	conf := ConfidenceMedium
	if actualRank-expectedRank >= 2 {
		conf = ConfidenceHigh
	}

	return Finding{
		Kind:            KindModelTierOverspend,
		SessionKey:      row.Key,
		Project:         row.Project,
		Label:           row.Label,
		ActualModel:     row.Model,
		ExpectedModel:   expected,
		ComplexityTier:  c.Tier,
		QualityBand:     quality,
		Confidence:      conf,
		Turns:           row.Turns,
		ActualCostUSD:   row.CostUSD,
		ExpectedCostUSD: expectedCost,
		WastedUSD:       wasted,
		Explanation: fmt.Sprintf(
			"task scored %s (%s band) -> %s warranted, but ran on %s; repricing this session's tokens at %s would cost ~$%.2f vs ~$%.2f",
			c.Tier, quality, expected, row.Model, expected, expectedCost, row.CostUSD),
	}, true
}
