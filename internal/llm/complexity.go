package llm

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Complexity is a deterministic, token-free estimate of how hard a task is,
// used to pick a model TIER before spending anything. Tier is one of "trivial",
// "simple", "moderate", or "hard"; QualityForTier maps it to a RoutePref.Quality
// band. The estimate is pure NLP (length + structure + wording), never a model
// call -- so complexity-aware routing stays free, the whole point of it.
type Complexity struct {
	Tier   string `json:"tier"`
	Score  int    `json:"score"`
	Reason string `json:"reason"`
}

var (
	codeFenceRE  = regexp.MustCompile("```")
	pathRE       = regexp.MustCompile(`\b[\w./-]+\.(go|swift|py|ts|tsx|js|jsx|rs|java|rb|c|h|cc|cpp|hpp|md|toml|json|ya?ml|sh|sql)\b`)
	stepRE       = regexp.MustCompile(`(?m)^\s*(?:\d+[.)]|[-*])\s+`)
	actionVerbRE = regexp.MustCompile(`(?i)\b(add|implement|create|wire|build|integrate|support|handle|update|change|introduce|expose|write)\b`)
)

// hardKW are deep-work terms: work that rewards the strongest model.
var hardKW = []string{
	"refactor", "architect", "design", "debug", "root cause", "race condition",
	"concurren", "deadlock", "goroutine", "migrate", "optimiz", "performance",
	"security", "vulnerab", "prove", "algorithm", "distributed", "why does",
	"why is", "trade-off", "tradeoff", "across the", "end-to-end", "rewrite",
	"redesign", "throughput", "latency", "reason about", "edge case", "regression",
}

// easyKW are simple-transform terms: mechanical work a small model handles.
var easyKW = []string{
	"rename", "typo", "reword", "spelling", "lint", "bump", "one-liner",
	"tldr", "summariz", "summary", "title", "classify", "categorize",
	"extract", "translate", "capitalize", "indent", "reformat", "format the",
	"tag ", "list the",
}

// EstimateComplexity scores a task prompt from its length, structure (code
// fences, file references, multi-step lists), and wording. Deterministic; no
// model, no tokens.
func EstimateComplexity(prompt string) Complexity {
	trimmed := strings.TrimSpace(prompt)
	t := strings.ToLower(trimmed)
	if t == "" {
		return Complexity{Tier: "simple", Score: 0, Reason: "empty task"}
	}
	words := len(strings.Fields(t))
	score := 0
	var why []string

	switch {
	case words >= 120:
		score += 3
		why = append(why, "long")
	case words >= 45:
		score += 2
		why = append(why, "multi-sentence")
	case words >= 18:
		score++
	}
	if codeFenceRE.MatchString(prompt) {
		score += 2
		why = append(why, "code block")
	}
	switch fp := pathRE.FindAllString(t, -1); {
	case len(fp) >= 2:
		score += 2
		why = append(why, "multiple files")
	case len(fp) == 1:
		score++
	}
	switch s := stepRE.FindAllString(prompt, -1); {
	case len(s) >= 3:
		score += 2
		why = append(why, "multi-step")
	case len(s) == 2:
		score++
	}
	// Two or more distinct dev action verbs ("add ... and update ...") signal a
	// multi-part change -> at least moderate.
	verbs := map[string]bool{}
	for _, v := range actionVerbRE.FindAllString(t, -1) {
		verbs[v] = true
	}
	if len(verbs) >= 2 {
		score += 2
		why = append(why, "multi-part")
	}

	hardHits := 0
	for _, kw := range hardKW {
		if strings.Contains(t, kw) {
			hardHits++
		}
	}
	if hardHits > 0 {
		// One deep-work term already lifts a task to at least moderate (never the
		// cheapest on-device model); two compound to hard even when short (a
		// terse "debug the deadlock" is hard despite few words). Capped so a
		// keyword-heavy prompt can't run away.
		add := 4 + 2*(hardHits-1)
		if add > 6 {
			add = 6
		}
		score += add
		why = append(why, "deep-work terms")
	}
	easyHits := 0
	for _, kw := range easyKW {
		if strings.Contains(t, kw) {
			easyHits++
		}
	}
	// Simple-transform wording only pulls DOWN when no deep-work term is present
	// (a "refactor and summarize" is still a refactor).
	if easyHits > 0 && hardHits == 0 {
		score -= 2
		why = append(why, "simple-transform terms")
	}

	tier := "moderate"
	switch {
	case score <= 0:
		tier = "trivial"
	case score <= 2:
		tier = "simple"
	case score <= 5:
		tier = "moderate"
	default:
		tier = "hard"
	}
	reason := tier
	if len(why) > 0 {
		reason = tier + ": " + strings.Join(why, ", ")
	}
	return Complexity{Tier: tier, Score: score, Reason: reason}
}

// QualityForTier maps a complexity tier to a RoutePref.Quality band. trivial/
// simple -> "low" (cheapest, on-device-first), moderate -> "medium" (a capable
// cheap model), hard -> "high" (strongest coding model).
func QualityForTier(tier string) string {
	switch tier {
	case "trivial", "simple":
		return "low"
	case "hard":
		return "high"
	default:
		return "medium"
	}
}

// localSizeRE pulls a parameter count out of a model name ("...:32b", "-13b",
// "llama3.2:3b" -> 3). The size a model advertises in its name is the primary
// capability signal for a local server.
var localSizeRE = regexp.MustCompile(`(\d+)\s*x?\s*b\b`)

// inferLocalTier guesses a local model's capability tier from its NAME (no
// network): parameter count is primary, a few name hints secondary. Returns ""
// when the name encodes nothing usable, so the caller can fall back.
func inferLocalTier(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return ""
	}
	if mt := localSizeRE.FindStringSubmatch(m); mt != nil {
		if b, err := strconv.Atoi(mt[1]); err == nil {
			switch {
			case b >= 27: // 30B+ coder-class
				return "high"
			case b >= 7: // 7-20B general
				return "medium"
			default: // <7B
				return "low"
			}
		}
	}
	if strings.Contains(m, "mini") || strings.Contains(m, "tiny") || strings.Contains(m, "small") {
		return "low"
	}
	return ""
}

// EffectiveLocalTier is the capability tier commandem trusts the local server at:
// an explicit COMMANDEM_LOCAL_LLM_TIER (low|medium|high) wins, else it is inferred
// from COMMANDEM_LOCAL_LLM_MODEL's name, else "medium" (assume mid-capable; the
// env overrides). This is the auto-detected "lean on local" dial -- a big local
// model earns higher-tier routing without any config; a small one is caught by
// LocalAdequacyNote before it answers.
func EffectiveLocalTier() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_TIER"))) {
	case "high":
		return "high"
	case "medium", "mid":
		return "medium"
	case "low":
		return "low"
	}
	if t := inferLocalTier(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL")); t != "" {
		return t
	}
	return "medium"
}

// localLeanCovers reports whether the local server is capable enough (per
// EffectiveLocalTier) to be PREFERRED at the given quality band: a high-tier
// local model leads every route; a medium one leads low/medium; a low one only
// the cost-first route. Apple's fixed-small on-device model is never promoted
// this way -- only the variable-capability `local` server.
func localLeanCovers(quality string) bool {
	if strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_URL")) == "" {
		return false // no local server configured -> nothing to lean on
	}
	switch EffectiveLocalTier() {
	case "high":
		return true
	case "medium":
		q := strings.ToLower(quality)
		return q == "low" || q == "medium" // NOT high/"" (quality-first)
	default:
		return false
	}
}

// LocalAdequacyNote returns a human advisory when a local model is configured
// but looks UNDER-powered for the requested quality band, else "". It is the
// "display a message if the model is inadequate" surface: the route verb prints
// it so a too-small local model (a 3B answering a hard task) is flagged before
// it produces a weak result, not discovered after.
func LocalAdequacyNote(quality string) string {
	model := strings.TrimSpace(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"))
	if model == "" {
		return ""
	}
	tier := EffectiveLocalTier()
	need := strings.ToLower(quality)
	if need == "" {
		need = "high"
	}
	inadequate := (need == "high" && tier != "high") || (need == "medium" && tier == "low")
	if !inadequate {
		return ""
	}
	return fmt.Sprintf("local model %q looks %s-tier for a %s task; a larger local model or a cloud provider will do better (COMMANDEM_LOCAL_LLM_TIER overrides)", model, tier, quality)
}

// promoteLocal moves "local" to the front of the routing order (preserving the
// rest), so a lean-covered band prefers the local server. A no-op if local
// isn't in the list.
func promoteLocal(order []string) []string {
	out := make([]string, 0, len(order))
	out = append(out, "local")
	for _, name := range order {
		if name != "local" {
			out = append(out, name)
		}
	}
	return out
}
