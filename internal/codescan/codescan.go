package codescan

import (
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Finding is one rule hit at one location. Snippet is always redaction-
// applied (secrets.Apply) before being stored or displayed, even for
// non-credential rules, matching the project-wide "redact at every display
// surface" doctrine (defense in depth: a credential could appear on the same
// line as an unrelated finding, e.g. a debug eval() call over a literal).
type Finding struct {
	RuleID   string   `json:"rule_id"`
	Language string   `json:"language"`
	Category string   `json:"category"`
	Severity Severity `json:"severity"`
	Path     string   `json:"path"`
	Line     int      `json:"line"`
	Message  string   `json:"message"`
	Snippet  string   `json:"snippet,omitempty"`
}

// maxSnippetLen bounds a finding's stored/displayed snippet so one very long
// generated line (minified JS, a packed data literal) can't blow up output.
const maxSnippetLen = 200

// Check runs every applicable rule (PathFilter(path) == true) against
// content and returns the findings, sorted by line then rule ID for
// deterministic output. It is pure: no I/O, no network, no subprocess --
// safe to call per-keystroke from a hook as well as per-file from a fleet
// scan.
func Check(path, content string) []Finding {
	return checkWith(Rules, path, content)
}

// checkWith is Check's injectable-ruleset twin, used by the precision-gate
// tests (codescan_test.go's TestPrecisionGateCatchesBroadenedRule) to score a
// deliberately-broadened rule variant against the real corpus WITHOUT
// mutating the shipped, frozen Rules -- proving the gate would catch such a
// regression rather than asserting it would.
func checkWith(rules []Rule, path, content string) []Finding {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	var out []Finding
	for _, r := range rules {
		if r.PathFilter != nil && !r.PathFilter(path) {
			continue
		}
		if r.Match == nil {
			continue
		}
		for _, ln := range r.Match(lines) {
			if ln < 1 || ln > len(lines) {
				continue
			}
			out = append(out, Finding{
				RuleID: r.ID, Language: r.Language, Category: r.Category,
				Severity: r.Severity, Path: path, Line: ln,
				Message: r.Description,
				Snippet: snippetFor(lines[ln-1]),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].RuleID < out[j].RuleID
	})
	return out
}

func snippetFor(line string) string {
	s := secrets.Apply(strings.TrimSpace(line))
	if len(s) > maxSnippetLen {
		s = s[:maxSnippetLen] + "..."
	}
	return s
}

// CountBy tallies findings by severity, mirroring vulnscan.CountBy so the two
// fleet-wide scan surfaces present counts the same shape.
type Counts struct {
	Critical int `json:"critical,omitempty"`
	High     int `json:"high,omitempty"`
	Medium   int `json:"medium,omitempty"`
	Low      int `json:"low,omitempty"`
	Total    int `json:"total,omitempty"`
}

func CountBy(findings []Finding) Counts {
	var c Counts
	for _, f := range findings {
		switch f.Severity {
		case SeverityCritical:
			c.Critical++
		case SeverityHigh:
			c.High++
		case SeverityMedium:
			c.Medium++
		case SeverityLow:
			c.Low++
		}
		c.Total++
	}
	return c
}
