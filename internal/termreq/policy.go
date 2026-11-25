package termreq

import (
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Verdict is the deterministic policy outcome for a command line.
type Verdict struct {
	Verdict string `json:"verdict"` // allow | ask | deny
	Entry   string `json:"entry,omitempty"`
	Source  string `json:"source,omitempty"`
}

// segmentSplit cuts a command line at shell separators so a deny rule cannot
// hide behind `ls && git push`. policy.Test matches a token prefix of the whole
// line, so each segment is judged on its own. Best-effort: a wrapped command
// (`sh -c`, command substitution built at run time) can still slip past a
// name-based list; the real boundary is the owner's click.
var segmentSplit = regexp.MustCompile("[\n;&|(){}`]|\\$\\(")

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=\S*$`)

// Judge evaluates text (every line, every segment) against the effective policy
// for workingDir. The worst verdict wins: deny over ask over allow.
func Judge(workingDir, text string) Verdict {
	eff := policy.EffectiveFor(workingDir)
	rank := map[string]int{"allow": 0, "ask": 1, "deny": 2}
	worst := Verdict{Verdict: "allow"}
	consider := func(cmd string) {
		cmd = strings.TrimSpace(cmd)
		for {
			f := strings.Fields(cmd)
			if len(f) > 1 && assignment.MatchString(f[0]) {
				cmd = strings.TrimSpace(strings.TrimPrefix(cmd, f[0]))
				continue
			}
			break
		}
		if cmd == "" {
			return
		}
		v, rule := eff.Test(cmd)
		if rank[v] > rank[worst.Verdict] {
			worst = Verdict{Verdict: v, Entry: rule.Entry, Source: rule.Source}
		}
	}
	consider(text)
	for _, seg := range segmentSplit.Split(text, -1) {
		consider(seg)
	}
	return worst
}
