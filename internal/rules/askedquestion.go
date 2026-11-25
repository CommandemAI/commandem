package rules

import "strings"

// AnchorLastAsk is the Anchor value for a waiting chat with no explicit owner
// step: the last assistant message, which is the one that ended with a question
// or an options block (AsksOwner requires the agent's last turn to be it).
const AnchorLastAsk = "last-ask"

// AskedQuestion extracts what a waiting chat asks from the tail of the last
// assistant message: the first line of the question, and the choices of an
// ```options or ```options-multi block when there is one. Deterministic text
// handling only; no model output. question is empty when the tail has neither.
//
// With an options block the question is the last non-empty line before the
// fence (the line that introduces the choices); otherwise it is the last
// non-empty line that ends with a question mark, else the last non-empty line.
func AskedQuestion(tail string) (question string, options []string) {
	lines := strings.Split(strings.ReplaceAll(tail, "\r\n", "\n"), "\n")
	fenceAt := -1
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "```options") {
			fenceAt = i
			break
		}
	}
	if fenceAt >= 0 {
		for _, l := range lines[fenceAt+1:] {
			l = strings.TrimSpace(l)
			if l == "```" {
				break
			}
			if l != "" {
				options = append(options, l)
			}
		}
		lines = lines[:fenceAt]
	}
	question = lastQuestionLine(lines, fenceAt >= 0)
	return question, options
}

func lastQuestionLine(lines []string, anyLine bool) string {
	fallback := ""
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || l == "```" || l == "-" || l == "*" {
			continue
		}
		if anyLine || strings.HasSuffix(l, "?") {
			return clipRunes(l, 160)
		}
		if fallback == "" {
			fallback = l
		}
	}
	return clipRunes(fallback, 160)
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
