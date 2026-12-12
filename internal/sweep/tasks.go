// Package sweep is the routing pilot's task set + analysis (the study Exp B).
// It answers the pre-registered headroom question: across a cost-graded ladder
// of model tiers, how much cheaper is ORACLE routing (per task, the cheapest
// tier that passes) than always using the strongest -- and is the "borderline
// band" (tasks where tiers disagree) big enough for routing to matter at all?
//
// The tasks are REGEX-GENERATION problems, graded easy/medium/hard. The model
// emits a regex; the checker EXECUTES it (Go RE2 -- linear time, no arbitrary
// code, safe to run untrusted patterns) against labelled positive/negative
// cases. Negative cases are chosen so an UNANCHORED pattern wrongly matches, so
// passing requires real validation skill, not a loose \d+. A handful of
// deterministic short-answer tasks anchor the easy end. This is a safe,
// self-contained PROXY benchmark for the pilot; the full sweep swaps in
// LiveCodeBench with executed unit tests (the routing pilot sweep note (internal)).
package sweep

import (
	"regexp"
	"strings"
)

// Difficulty is the AUTHOR's label (for reporting only); the real difficulty is
// the measured per-tier pass rate.
type Difficulty string

const (
	Easy   Difficulty = "easy"
	Medium Difficulty = "medium"
	Hard   Difficulty = "hard"
)

// Task is one gradeable problem: a prompt and a deterministic checker over the
// model's raw output.
type Task struct {
	ID         string
	Difficulty Difficulty
	Prompt     string
	Check      func(out string) bool
}

type reCase struct {
	in   string
	want bool
}

// regexTask builds a task whose checker extracts a regex from the model output
// and requires it to classify EVERY case correctly.
func regexTask(id string, d Difficulty, prompt string, cases []reCase) Task {
	return Task{
		ID: id, Difficulty: d,
		Prompt: prompt + "\n\nOutput ONLY the regular expression, no explanation.",
		Check:  func(out string) bool { return regexClassifies(out, cases) },
	}
}

// answerTask builds a task whose checker looks for a required substring
// (lowercased) in the output -- the deterministic short-answer end.
func answerTask(id string, d Difficulty, prompt string, wants ...string) Task {
	return Task{
		ID: id, Difficulty: d, Prompt: prompt,
		Check: func(out string) bool {
			lo := strings.ToLower(out)
			for _, w := range wants {
				if strings.Contains(lo, w) {
					return true
				}
			}
			return false
		},
	}
}

// Tasks is the pilot battery.
func Tasks() []Task {
	return []Task{
		// --- easy: short deterministic answers (all tiers should pass) ---
		answerTask("ans-http-404", Easy, "What HTTP status code means 'Not Found'? Number only.", "404"),
		answerTask("ans-bsearch", Easy,
			"What is the worst-case time complexity of binary search on a sorted array of n elements? Give the Big-O.",
			"log n", "log(n)", "logn"),

		// --- easy regex ---
		regexTask("re-digits5", Easy,
			"Write a regex that matches EXACTLY a 5-digit US ZIP code and rejects anything longer or shorter.",
			[]reCase{{"12345", true}, {"1234", false}, {"123456", false}, {"12a45", false}}),

		// --- medium: harder answers + validation regexes ---
		answerTask("ans-master", Medium,
			"Using the Master theorem, what is the closed-form solution to T(n) = 2T(n/2) + O(n)? Give the Big-O.",
			"n log n", "n*log", "nlogn", "n log(n)"),
		regexTask("re-zip4", Medium,
			"Write a regex matching a US ZIP+4 code: five digits, optionally followed by a hyphen and four digits (e.g. 12345 or 12345-6789).",
			[]reCase{{"12345", true}, {"12345-6789", true}, {"12345-678", false}, {"123456789", false}, {"12345-", false}}),
		regexTask("re-isodate", Medium,
			"Write a regex matching an ISO date in YYYY-MM-DD form (month 01-12, day 01-31; range-check the month and day fields).",
			[]reCase{{"2026-08-29", true}, {"2026-13-01", false}, {"2026-00-10", false}, {"2026-08-32", false}, {"26-08-29", false}}),

		// --- hard: validation regexes with real range constraints ---
		regexTask("re-ipv4", Hard,
			"Write a regex that matches a valid IPv4 address where each of the four octets is 0-255.",
			[]reCase{{"192.168.0.1", true}, {"255.255.255.255", true}, {"0.0.0.0", true}, {"256.1.1.1", false}, {"1.2.3", false}, {"1.2.3.4.5", false}, {"999.1.1.1", false}}),
		regexTask("re-semver", Hard,
			"Write a regex matching a semantic version like 1.2.3 or 1.2.3-alpha.1 (three dot-separated numbers, optional pre-release suffix).",
			[]reCase{{"1.2.3", true}, {"1.2.3-alpha.1", true}, {"1.2", false}, {"1.2.3.4", false}, {"v1.2.3", false}}),
		regexTask("re-time24", Hard,
			"Write a regex matching a 24-hour time HH:MM:SS where HH is 00-23, MM and SS are 00-59.",
			[]reCase{{"00:00:00", true}, {"23:59:59", true}, {"24:00:00", false}, {"12:60:00", false}, {"9:00:00", false}}),

		// --- expansion batch (2026-08-29): more coverage per difficulty band ---
		answerTask("ans-json-null", Easy, "In JSON, which literal represents an absent or empty value? One word.", "null"),
		answerTask("ans-sql-distinct", Easy, "Which SQL keyword removes duplicate rows from a SELECT result? One word.", "distinct"),
		regexTask("re-lowerword", Easy,
			"Write a regex matching a string of ONE OR MORE lowercase ASCII letters and nothing else.",
			[]reCase{{"hello", true}, {"Hello", false}, {"hi5", false}, {"", false}, {"ab c", false}}),
		regexTask("re-hexcolor", Easy,
			"Write a regex matching a hex color: a # followed by EXACTLY six hex digits (e.g. #1a2b3c).",
			[]reCase{{"#1a2b3c", true}, {"#1A2B3C", true}, {"#fff", false}, {"1a2b3c", false}, {"#1a2b3g", false}, {"#1a2b3c0", false}}),

		answerTask("ans-nested-loops", Medium,
			"What is the time complexity of two nested loops that each iterate over n elements? Big-O.",
			"n^2", "n²", "n*n", "quadratic", "n squared"),
		answerTask("ans-http-post", Medium,
			"Which HTTP method is conventionally used to CREATE a new resource? One word.", "post"),
		regexTask("re-uuid", Medium,
			"Write a regex matching a UUID: 8-4-4-4-12 hexadecimal digits separated by hyphens (e.g. 550e8400-e29b-41d4-a716-446655440000).",
			[]reCase{{"550e8400-e29b-41d4-a716-446655440000", true}, {"550e8400e29b41d4a716446655440000", false}, {"550e8400-e29b-41d4-a716-44665544000", false}, {"zz0e8400-e29b-41d4-a716-446655440000", false}}),
		regexTask("re-usphone", Medium,
			"Write a regex matching a US phone number in the exact form 123-456-7890.",
			[]reCase{{"123-456-7890", true}, {"1234567890", false}, {"123-45-7890", false}, {"123-456-789", false}, {"123-456-78900", false}}),

		answerTask("ans-log-master", Hard,
			"Using the Master theorem, T(n) = T(n/2) + O(1) solves to what? Give the Big-O.",
			"log n", "log(n)", "logn", "logarithmic"),
		answerTask("ans-dijkstra", Hard,
			"With a binary heap, what is the time complexity of Dijkstra's algorithm on a graph with V vertices and E edges? Big-O.",
			"(v+e) log v", "(e+v) log v", "e log v", "elogv", "(v + e) log v", "(e + v) log v"),
		regexTask("re-float", Hard,
			"Write a regex matching an optionally-signed decimal number with an optional exponent: digits are required before AND after any decimal point (e.g. -12.5, +3, 6.02e23), but 3. and .5 are invalid.",
			[]reCase{{"-12.5", true}, {"+3", true}, {"6.02e23", true}, {"3.", false}, {".5", false}, {"1e", false}, {"abc", false}}),
		regexTask("re-ccard", Hard,
			"Write a regex matching a 16-digit card number as four groups of four digits separated by hyphens (e.g. 1234-5678-9012-3456).",
			[]reCase{{"1234-5678-9012-3456", true}, {"1234567890123456", false}, {"1234-5678-9012-345", false}, {"1234-5678-9012-34567", false}, {"12a4-5678-9012-3456", false}}),
	}
}

// --- the safe regex checker -------------------------------------------------

var (
	fenceRe    = regexp.MustCompile("(?s)```[a-zA-Z]*\\n?(.*?)```")
	backtickRe = regexp.MustCompile("`([^`]+)`")
	slashRe    = regexp.MustCompile(`/([^/\n]{2,})/`) // /pattern/ embedded in prose
)

// regexClassifies extracts candidate patterns from the model output and returns
// true iff ANY candidate compiles (RE2) and classifies every case correctly.
// Trying all candidates is deliberate leniency: a model that wraps the right
// regex in prose still gets credit.
func regexClassifies(out string, cases []reCase) bool {
	for _, cand := range regexCandidates(out) {
		re, err := regexp.Compile(cand)
		if err != nil {
			continue // e.g. PCRE lookahead RE2 rejects -- that candidate just fails
		}
		ok := true
		for _, c := range cases {
			if re.MatchString(c.in) != c.want {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// regexCandidates pulls plausible patterns from a model response: fenced blocks,
// backtick spans, slash-delimited literals, and each non-empty line, plus the
// whole trimmed output. De-duped, length-capped.
func regexCandidates(out string) []string {
	seen := map[string]bool{}
	var cands []string
	add := func(s string) {
		s = cleanCandidate(s)
		if s == "" || len(s) > 2000 || seen[s] {
			return
		}
		seen[s] = true
		cands = append(cands, s)
	}
	for _, m := range fenceRe.FindAllStringSubmatch(out, -1) {
		add(m[1])
	}
	for _, m := range backtickRe.FindAllStringSubmatch(out, -1) {
		add(m[1])
	}
	for _, m := range slashRe.FindAllStringSubmatch(out, -1) {
		add(m[1])
	}
	for _, ln := range strings.Split(out, "\n") {
		add(ln)
	}
	add(out)
	return cands
}

// cleanCandidate strips wrappers models add around a regex: surrounding
// whitespace, /slashes/, quotes, and a leading "Regex:"/"Answer:" label.
func cleanCandidate(s string) string {
	s = strings.TrimSpace(s)
	for _, pre := range []string{"regex:", "answer:", "pattern:", "regexp:"} {
		if low := strings.ToLower(s); strings.HasPrefix(low, pre) {
			s = strings.TrimSpace(s[len(pre):])
		}
	}
	// /pattern/ or /pattern/flags -> pattern
	if strings.HasPrefix(s, "/") {
		if i := strings.LastIndex(s, "/"); i > 0 {
			s = s[1:i]
		}
	}
	s = strings.Trim(s, "`")
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(s)
}
