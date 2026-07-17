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

// severeKW are deep-work terms that make a task HARD on their own: naming one
// of these IS the task (a refactor, a race, an optimization pass), and routing
// it to a cheap model produces confidently wrong output. First hit +6.
var severeKW = []string{
	"refactor", "architect", "root cause", "race condition", "concurren",
	"deadlock", "goroutine", "optimiz", "security", "vulnerab", "distributed",
	"rewrite", "redesign", "throughput", "migrat",
}

// hardKW are deep-work terms: work that rewards the strongest model. One hit
// lifts to at least moderate; combined with anything else they compound to hard.
var hardKW = []string{
	"design", "debug", "performance", "prove", "algorithm", "why does",
	"why is", "why are", "why won't", "trade-off", "tradeoff", "across the",
	"end-to-end", "latency", "reason about", "edge case", "regression",
}

// diagRE are DEFECT/DIAGNOSIS signals: the prompt describes something
// misbehaving (crash, freeze, lag, wrong output, works-then-fails). Diagnosing
// a defect is root-cause work -- the opposite of a mechanical transform -- so
// these weigh like deep-work terms. This class existed as a blind spot: a bug
// report like "changing the model caused the chat to reload and massive lag"
// scored ~0 and was routed to the cheapest model (the eval corpus pins it now).
// "error message(s)" is stripped first: editing an error message is a common
// MECHANICAL ask ("reword the error message"), not a defect being reported.
var errorMessageRE = regexp.MustCompile(`(?i)\berror messages?\b`)
var diagRE = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(crash\w*|freez\w*|frozen|hang(s|ing)?|lag(g\w*)?|laggy|stale|flaky|intermittent\w*|sluggish|slow\w*|leak\w*)\b`),
	regexp.MustCompile(`(?i)\b(doesn'?t|does not|isn'?t|is not|won'?t|will not|no longer|does nothing|nothing happens|stopped working|not working)\b`),
	regexp.MustCompile(`(?i)\b(incorrect\w*|wrong\w*|unexpected\w*|broken|bugg?y?\b|glitch\w*|misbehav\w*|behaves? differently|not fixed)\b`),
	regexp.MustCompile(`(?i)\b(fails?|failing|failed)\b`),
	regexp.MustCompile(`(?i)\b(succeed\w*|pass\w*|works?)\b[^.?!]{0,60}\bbut\b`), // "passes locally but ..."
	regexp.MustCompile(`(?i)\b(sometimes|randomly|occasionally)\b`),              // intermittence = the hardest bugs
	regexp.MustCompile(`(?i)\bdon'?t know why\b`),
	regexp.MustCompile(`(?i)\bcaused?\b`), // causal defect narrative ("this caused the app to ...")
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
	// Dev action verbs: one ("add a --json flag") is a real change request --
	// at least simple, never trivial. Two or more distinct ones ("add ... and
	// update ...") signal a multi-part change -> at least moderate.
	verbs := map[string]bool{}
	for _, v := range actionVerbRE.FindAllString(t, -1) {
		verbs[v] = true
	}
	switch {
	case len(verbs) >= 2:
		score += 2
		why = append(why, "multi-part")
	case len(verbs) == 1:
		score++
	}

	severeHits := 0
	for _, kw := range severeKW {
		if strings.Contains(t, kw) {
			severeHits++
		}
	}
	hardHits := 0
	for _, kw := range hardKW {
		if strings.Contains(t, kw) {
			hardHits++
		}
	}
	// Defect/diagnosis wording (strip "error message" first -- editing one is a
	// mechanical ask, not a defect report).
	diagT := errorMessageRE.ReplaceAllString(t, "")
	diagHits := 0
	for _, re := range diagRE {
		if re.MatchString(diagT) {
			diagHits++
		}
	}

	deep := severeHits + hardHits + diagHits
	if deep > 0 {
		// A severe term is hard on its own (+6). Otherwise the first deep-work /
		// defect signal lifts to at least moderate (+4) and additional distinct
		// signals compound (+2 each) toward hard -- a terse "debug the deadlock"
		// or a two-symptom bug report is hard despite few words. Capped so a
		// keyword-heavy prompt can't run away.
		add := 4 + 2*(deep-1)
		if severeHits > 0 {
			add = 6 + 2*(deep-1)
		}
		if add > 8 {
			add = 8
		}
		score += add
		switch {
		case diagHits > 0 && severeHits+hardHits == 0:
			why = append(why, "defect/diagnosis wording")
		case diagHits > 0:
			why = append(why, "deep-work + defect wording")
		default:
			why = append(why, "deep-work terms")
		}
	}
	easyHits := 0
	for _, kw := range easyKW {
		if strings.Contains(t, kw) {
			easyHits++
		}
	}
	// Simple-transform wording only pulls DOWN when nothing deep is present
	// (a "refactor and summarize" is still a refactor).
	if easyHits > 0 && deep == 0 {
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
	// MEASURED beats inferred: a cached `commandem model --grade` battery run
	// saw the model actually answer; a name regex only saw its filename. The
	// fit cap still applies (a grade measured on one machine can ride
	// settings-sync to a smaller one).
	if t := MeasuredTier(); t != "" {
		if FitVerdict(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"), SystemRAMGB()) == "exceeds" {
			return "low"
		}
		return t
	}
	if t := inferLocalTier(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL")); t != "" {
		// System awareness: a name-inferred tier is meaningless if the weights
		// don't fit this machine's RAM -- a 70B "high" that swaps is worse than
		// a 7B that runs. Cap the AUTO-inferred tier to low on an exceeds
		// verdict so promotion never routes real work at an unservable model.
		// An EXPLICIT COMMANDEM_LOCAL_LLM_TIER (above) still overrides: the user
		// may know better (external GPU box behind the same URL, etc.).
		if FitVerdict(os.Getenv("COMMANDEM_LOCAL_LLM_MODEL"), SystemRAMGB()) == "exceeds" {
			return "low"
		}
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
