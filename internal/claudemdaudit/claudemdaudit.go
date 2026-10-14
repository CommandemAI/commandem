// Package claudemdaudit grades the quality of the NON-managed portion of a
// project's CLAUDE.md / AGENTS.md -- the prose a human wrote, as opposed to
// the delimited block `commandem brief` writes and owns (internal/brief).
// It is deterministic (no LLM call): a fixed set of checks against the text
// and the real repo tree, scored into an A-F letter grade with per-finding
// fixes. It never rewrites anything; `internal/health`'s claudemd_quality
// check surfaces the grade, report-only.
//
// Scope note (Mission 840): `anthropics/claude-plugins-official`'s
// claude-md-management plugin (Apache-2.0) proved the idea -- grade a
// CLAUDE.md against a rubric instead of letting it silently rot -- but its
// rubric runs as an LLM-judged skill. This package is an independent,
// from-scratch, deterministic rubric (own wording, own categories, own
// thresholds); nothing here is copied from that plugin's prompt text.
package claudemdaudit

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// Grade is a letter grade A-F.
type Grade string

const (
	GradeA Grade = "A"
	GradeB Grade = "B"
	GradeC Grade = "C"
	GradeD Grade = "D"
	GradeF Grade = "F"
)

// Severity ranks a Finding for TopGaps ordering (most severe first).
type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
)

var severityRank = map[Severity]int{
	SeverityCritical: 0,
	SeverityHigh:     1,
	SeverityMedium:   2,
	SeverityLow:      3,
}

// Finding is one rubric gap, with its own fix suggestion. Report-only: the
// audit never edits the file itself -- content judgment needs a human, same
// as the rest of commandem's "never silently rewrite your prose" posture.
type Finding struct {
	Check    string   `json:"check"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Fix      string   `json:"fix"`
}

// Report is the outcome of grading one CLAUDE.md/AGENTS.md's content.
type Report struct {
	Grade           Grade     `json:"grade"`
	Score           int       `json:"score"` // 0-100
	WordCount       int       `json:"word_count"`
	HasManagedBlock bool      `json:"has_managed_block"`
	Findings        []Finding `json:"findings"`
}

// TopGaps returns up to n findings, most severe first (stable otherwise),
// for a short one-line health-check summary.
func (r Report) TopGaps(n int) []Finding {
	sorted := make([]Finding, len(r.Findings))
	copy(sorted, r.Findings)
	sort.SliceStable(sorted, func(i, j int) bool {
		return severityRank[sorted[i].Severity] < severityRank[sorted[j].Severity]
	})
	if n < len(sorted) {
		sorted = sorted[:n]
	}
	return sorted
}

// Size-budget thresholds (word count of the non-managed content). Below
// minWords there is nothing for an agent to work from; above maxWords the
// doc risks blowing an agent's per-session context budget (the same
// "a read cap is not a render cap" discipline the menubar's document
// panes carry, applied to prompt content instead of rendered pixels).
const (
	minWords = 20
	maxWords = 8000
)

// Audit grades content (the full CLAUDE.md/AGENTS.md file text, managed
// block included) for the project rooted at workingDir (used to resolve
// path/link references against the real tree). Deterministic and pure
// apart from the os.Stat calls that check referenced paths/links exist.
func Audit(workingDir, content string) Report {
	managed, nonManaged, hasManaged := splitManaged(content)
	wordCount := len(strings.Fields(nonManaged))
	spans := collectCodeSpans(nonManaged)

	var findings []Finding
	score := 0

	pts, f := scoreCommands(spans)
	score += pts
	findings = append(findings, f...)

	pts, f = scoreStalePaths(workingDir, spans)
	score += pts
	findings = append(findings, f...)

	pts, f = scoreDeadLinks(workingDir, nonManaged)
	score += pts
	findings = append(findings, f...)

	pts, f = scoreContradictions(managed, nonManaged)
	score += pts
	findings = append(findings, f...)

	pts, f, secretsFound := scoreSecrets(nonManaged)
	score += pts
	findings = append(findings, f...)

	pts, f = scoreSizeBudget(wordCount)
	score += pts
	findings = append(findings, f...)

	pts, f = scoreSections(nonManaged)
	score += pts
	findings = append(findings, f...)

	if score > 100 {
		score = 100
	}
	if score < 0 {
		score = 0
	}

	// Hard caps: an empty/near-empty doc or one leaking a credential is an F
	// no matter how the other categories happen to add up (both would
	// otherwise be rescued by categories that have "nothing to flag"
	// trivially, e.g. no path references at all in an empty file).
	if wordCount < minWords && score > 39 {
		score = 39
	}
	if secretsFound && score > 39 {
		score = 39
	}

	return Report{
		Grade:           gradeFromScore(score),
		Score:           score,
		WordCount:       wordCount,
		HasManagedBlock: hasManaged,
		Findings:        findings,
	}
}

func gradeFromScore(score int) Grade {
	switch {
	case score >= 90:
		return GradeA
	case score >= 80:
		return GradeB
	case score >= 70:
		return GradeC
	case score >= 60:
		return GradeD
	default:
		return GradeF
	}
}

// ----- managed-block split ---------------------------------------------

// splitManaged separates the commandem-owned `brief` block from the rest of
// the file (best-effort: an absent or malformed marker pair just means "no
// managed block found", matching brief.Merge's own refuse-on-ambiguity
// posture -- a self-referential quote of the markers in prose must not be
// torn apart).
func splitManaged(content string) (managed, nonManaged string, has bool) {
	if strings.Count(content, brief.StartMarker) != 1 || strings.Count(content, brief.EndMarker) != 1 {
		return "", content, false
	}
	si := strings.Index(content, brief.StartMarker)
	ei := strings.Index(content, brief.EndMarker)
	if ei < si {
		return "", content, false
	}
	endAfter := ei + len(brief.EndMarker)
	managed = content[si+len(brief.StartMarker) : ei]
	nonManaged = content[:si] + content[endAfter:]
	return managed, nonManaged, true
}

// ----- code span extraction ---------------------------------------------

var (
	fencedBlockRe = regexp.MustCompile("(?s)```[a-zA-Z0-9_-]*\n(.*?)```")
	inlineCodeRe  = regexp.MustCompile("`([^`\n]+)`")
)

// collectCodeSpans returns every backtick-delimited span in text -- one
// entry per fenced-block line, one per inline `span` -- the shared source
// data for the commands and stale-path checks (a command span has internal
// whitespace, a path span does not, so the two checks never double-count).
func collectCodeSpans(text string) []string {
	var spans []string
	remaining := fencedBlockRe.ReplaceAllStringFunc(text, func(block string) string {
		m := fencedBlockRe.FindStringSubmatch(block)
		if len(m) == 2 {
			for _, line := range strings.Split(m[1], "\n") {
				line = strings.TrimSpace(line)
				if line != "" {
					spans = append(spans, line)
				}
			}
		}
		return ""
	})
	for _, m := range inlineCodeRe.FindAllStringSubmatch(remaining, -1) {
		span := strings.TrimSpace(m[1])
		if span != "" {
			spans = append(spans, span)
		}
	}
	return spans
}

// ----- 1. build/test commands present -----------------------------------

const commandsWeight = 15

var (
	buildCmdRe = regexp.MustCompile(`(?i)\b(go build|npm run build|yarn build|pnpm build|cargo build|swift build|make|docker build|mvn (package|install)|gradle build|\./gradlew build|xcodebuild|dotnet build)\b`)
	testCmdRe  = regexp.MustCompile(`(?i)\b(go test|go vet|npm test|npm run test|yarn test|pnpm test|pytest|cargo test|swift test|dotnet test|make test|jest|vitest|mocha|rspec|tox|nox|ctest)\b`)
)

func scoreCommands(spans []string) (int, []Finding) {
	blob := strings.Join(spans, "\n")
	hasBuild := buildCmdRe.MatchString(blob)
	hasTest := testCmdRe.MatchString(blob)
	switch {
	case hasBuild && hasTest:
		return commandsWeight, nil
	case hasBuild || hasTest:
		missing := "test"
		if !hasBuild {
			missing = "build"
		}
		return 8, []Finding{{
			Check:    "commands",
			Severity: SeverityMedium,
			Message:  fmt.Sprintf("no %s command found in backticked code", missing),
			Fix:      fmt.Sprintf("add the %s command an agent should run, in a fenced or inline code span.", missing),
		}}
	default:
		return 0, []Finding{{
			Check:    "commands",
			Severity: SeverityCritical,
			Message:  "no build or test command found anywhere in backticked code",
			Fix:      "add a Build/Test section naming the exact commands an agent should run (e.g. `go build ./...`, `go test ./...`).",
		}}
	}
}

// ----- 2. stale path references ------------------------------------------

const stalePathsWeight = 15

var (
	noWhitespaceRe = regexp.MustCompile(`\s`)
	versionLikeRe  = regexp.MustCompile(`^v?\d+(\.\d+){1,3}$`)
	lineRefRe      = regexp.MustCompile(`:\d+(:\d+)?$`)
)

// isPathCandidate reports whether a whitespace-free backtick span looks
// like a repo-relative file/dir path rather than a flag, version number,
// glob, placeholder, or external (domain-rooted) import path.
func isPathCandidate(s string) bool {
	if s == "" || strings.ContainsAny(s, "*<>") || strings.Contains(s, "://") {
		return false
	}
	if strings.HasPrefix(s, "-") {
		return false
	}
	if versionLikeRe.MatchString(s) {
		return false
	}
	hasSlash := strings.Contains(s, "/")
	hasDot := strings.Contains(s, ".")
	if !hasSlash && !hasDot {
		return false
	}
	if hasSlash {
		first := strings.SplitN(s, "/", 2)[0]
		if strings.Contains(first, ".") {
			return false // e.g. golang.org/x/sync -- an external import path, not a repo path
		}
	}
	return true
}

func resolveCandidate(candidate string) string {
	c := lineRefRe.ReplaceAllString(candidate, "")
	c = strings.TrimPrefix(c, "./")
	return c
}

func scoreStalePaths(workingDir string, spans []string) (int, []Finding) {
	seen := map[string]bool{}
	var candidates []string
	for _, s := range spans {
		if noWhitespaceRe.MatchString(s) || !isPathCandidate(s) {
			continue
		}
		resolved := resolveCandidate(s)
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		candidates = append(candidates, resolved)
	}
	if len(candidates) == 0 {
		return stalePathsWeight, nil
	}
	var missing []string
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(workingDir, c)); err != nil {
			missing = append(missing, c)
		}
	}
	if len(missing) == 0 {
		return stalePathsWeight, nil
	}
	ratio := float64(len(missing)) / float64(len(candidates))
	pts := int(math.Round(stalePathsWeight * (1 - ratio)))
	if pts < 0 {
		pts = 0
	}
	sort.Strings(missing)
	shown := missing
	if len(shown) > 3 {
		shown = shown[:3]
	}
	sev := SeverityMedium
	if ratio > 0.5 {
		sev = SeverityHigh
	}
	return pts, []Finding{{
		Check:    "stale_path",
		Severity: sev,
		Message:  fmt.Sprintf("%d of %d referenced path(s) do not exist in the repo, e.g. `%s`", len(missing), len(candidates), strings.Join(shown, "`, `")),
		Fix:      "update or remove the stale path reference(s) -- the file likely moved or was renamed.",
	}}
}

// ----- 3. dead markdown links --------------------------------------------

const deadLinksWeight = 15

var mdLinkRe = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)

func scoreDeadLinks(workingDir, nonManaged string) (int, []Finding) {
	var checked, missing []string
	for _, m := range mdLinkRe.FindAllStringSubmatch(nonManaged, -1) {
		target := strings.TrimSpace(m[1])
		if i := strings.IndexAny(target, " \t"); i >= 0 {
			target = target[:i] // drop an optional "title" after the URL
		}
		if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		if i := strings.Index(target, "#"); i >= 0 {
			target = target[:i] // strip a fragment; "" means anchor-only, skip below
		}
		if target == "" {
			continue
		}
		checked = append(checked, target)
		if _, err := os.Stat(filepath.Join(workingDir, strings.TrimPrefix(target, "./"))); err != nil {
			missing = append(missing, target)
		}
	}
	if len(checked) == 0 || len(missing) == 0 {
		return deadLinksWeight, nil
	}
	ratio := float64(len(missing)) / float64(len(checked))
	pts := int(math.Round(deadLinksWeight * (1 - ratio)))
	if pts < 0 {
		pts = 0
	}
	sort.Strings(missing)
	shown := missing
	if len(shown) > 3 {
		shown = shown[:3]
	}
	return pts, []Finding{{
		Check:    "dead_link",
		Severity: SeverityMedium,
		Message:  fmt.Sprintf("%d of %d markdown link(s) point at a missing file: %s", len(missing), len(checked), strings.Join(shown, ", ")),
		Fix:      "fix or remove the dead link(s).",
	}}
}

// ----- 4. contradictions with the managed block --------------------------

const contradictionsWeight = 15

var (
	negationRe  = regexp.MustCompile(`(?i)\b(never|don'?t|do not|must not|avoid|shouldn'?t|should not)\b`)
	sentenceRe  = regexp.MustCompile(`[.!?\n]+`)
	wordTokenRe = regexp.MustCompile(`[a-z0-9]+`)
)

var contradictionStopwords = map[string]bool{
	"the": true, "a": true, "an": true, "to": true, "in": true, "on": true,
	"of": true, "for": true, "and": true, "or": true, "this": true,
	"that": true, "is": true, "are": true, "be": true, "with": true,
	"at": true, "as": true, "it": true, "its": true, "from": true,
	"you": true, "your": true, "never": true, "dont": true, "do": true,
	"not": true, "must": true, "avoid": true, "shouldnt": true, "should": true,
	"can": true, "will": true, "when": true, "then": true, "so": true,
	"if": true, "but": true, "all": true, "any": true, "into": true,
}

func splitSentences(text string) []string {
	var out []string
	for _, s := range sentenceRe.Split(text, -1) {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func signature(sentence string) map[string]bool {
	cleaned := strings.ToLower(strings.ReplaceAll(sentence, "`", ""))
	sig := map[string]bool{}
	for _, w := range wordTokenRe.FindAllString(cleaned, -1) {
		if len(w) < 3 || contradictionStopwords[w] {
			continue
		}
		sig[w] = true
	}
	return sig
}

func overlapCount(a, b map[string]bool) int {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return n
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// scoreContradictions flags prose that appears to instruct the OPPOSITE of
// a "never/don't/must not" directive in the managed block: a negative
// directive sentence's significant-word signature overlapping >=2 words
// with an AFFIRMATIVE (non-negated) sentence elsewhere in the file. This is
// a bounded heuristic, not an NLP parser -- it is deliberately conservative
// (requires real word overlap, not just topic proximity) to keep the false-
// positive rate low; see the unrelated-mention control test.
func scoreContradictions(managed, nonManaged string) (int, []Finding) {
	if strings.TrimSpace(managed) == "" {
		return contradictionsWeight, nil // nothing to compare against
	}
	var negatives []string
	for _, s := range splitSentences(managed) {
		if negationRe.MatchString(s) {
			negatives = append(negatives, s)
		}
	}
	if len(negatives) == 0 {
		return contradictionsWeight, nil
	}

	var findings []Finding
	for _, s := range splitSentences(nonManaged) {
		if negationRe.MatchString(s) {
			continue // itself negative/cautionary, not a contradiction
		}
		sigS := signature(s)
		if len(sigS) == 0 {
			continue
		}
		for _, neg := range negatives {
			sigNeg := signature(neg)
			if len(sigNeg) < 2 {
				continue
			}
			if overlapCount(sigS, sigNeg) >= 2 {
				findings = append(findings, Finding{
					Check:    "contradiction",
					Severity: SeverityHigh,
					Message:  fmt.Sprintf("prose %q may contradict the managed directive %q", truncate(s, 90), truncate(neg, 90)),
					Fix:      "resolve the conflict: update your prose, or update the directives file and re-run `commandem brief`.",
				})
				break
			}
		}
	}
	if len(findings) == 0 {
		return contradictionsWeight, nil
	}
	if len(findings) > 2 {
		findings = findings[:2]
	}
	pts := contradictionsWeight - 7*len(findings)
	if pts < 0 {
		pts = 0
	}
	return pts, findings
}

// ----- 5. secrets ----------------------------------------------------------

const secretsWeight = 15

func scoreSecrets(nonManaged string) (int, []Finding, bool) {
	found := secrets.Scan(nonManaged)
	if len(found) == 0 {
		return secretsWeight, nil, false
	}
	kindSet := map[string]bool{}
	for _, f := range found {
		kindSet[f.Kind] = true
	}
	kinds := make([]string, 0, len(kindSet))
	for k := range kindSet {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	return 0, []Finding{{
		Check:    "secret",
		Severity: SeverityCritical,
		Message:  fmt.Sprintf("likely credential(s) found (%s) -- %d occurrence(s)", strings.Join(kinds, ", "), len(found)),
		Fix:      "remove the credential immediately and rotate it; secrets never belong in a committed file.",
	}}, true
}

// ----- 6. size budget -------------------------------------------------------

const sizeBudgetWeight = 15

func scoreSizeBudget(wordCount int) (int, []Finding) {
	switch {
	case wordCount < minWords:
		return 0, []Finding{{
			Check:    "size_budget",
			Severity: SeverityCritical,
			Message:  fmt.Sprintf("content outside the managed block is only %d word(s) -- a coding agent has almost no context to work from", wordCount),
			Fix:      "document the build/test commands, architecture, and conventions an agent needs.",
		}}
	case wordCount > maxWords:
		return 4, []Finding{{
			Check:    "size_budget",
			Severity: SeverityMedium,
			Message:  fmt.Sprintf("content is very large (%d words) -- trim it to keep an agent's context budget tight", wordCount),
			Fix:      "move deep detail into docs/ and link to it; keep CLAUDE.md to what an agent needs every session.",
		}}
	default:
		return sizeBudgetWeight, nil
	}
}

// ----- 7. missing sections --------------------------------------------------

const sectionsWeight = 10

type sectionConcept struct {
	name     string
	keywords []string
}

var sectionConcepts = []sectionConcept{
	{"build/run instructions", []string{"build", "install", "run "}},
	{"test instructions", []string{"test"}},
	{"architecture", []string{"architecture", "layout", "structure", "directory"}},
	{"conventions", []string{"convention", "style", "commit"}},
}

func scoreSections(nonManaged string) (int, []Finding) {
	lower := strings.ToLower(nonManaged)
	found := 0
	var missing []string
	for _, c := range sectionConcepts {
		has := false
		for _, kw := range c.keywords {
			if strings.Contains(lower, kw) {
				has = true
				break
			}
		}
		if has {
			found++
		} else {
			missing = append(missing, c.name)
		}
	}
	pts := int(math.Round(sectionsWeight * float64(found) / float64(len(sectionConcepts))))
	if len(missing) == 0 {
		return pts, nil
	}
	sev := SeverityMedium
	if found == 0 {
		sev = SeverityHigh
	}
	return pts, []Finding{{
		Check:    "missing_section",
		Severity: sev,
		Message:  fmt.Sprintf("no mention of: %s", strings.Join(missing, ", ")),
		Fix:      "add a short section covering each missing topic so an agent isn't guessing.",
	}}
}
