package activity

import (
	"regexp"
	"strings"
)

// Significance values for Event.Significance. Additive, omitempty wire
// field: an event this classifier cannot place is left "" (SignificanceNone)
// rather than guessed into one of the three real buckets.
const (
	SignificanceNone        = ""
	SignificanceFeature     = "feature"
	SignificanceMaintenance = "maintenance"
	SignificanceAttention   = "attention"
)

// conventionalCommitType extracts a Conventional Commits 1.0 type (and its
// breaking marker) from a commit subject, e.g. "feat(cli): add --foo" ->
// ("feat", false), "refactor!: rename X" -> ("refactor", true). Returns ""
// when the subject does not open with a recognizable `type(scope)?!?:`
// prefix -- a merge commit, a one-off "wip", or any non-conventional
// subject -- so the caller can leave significance unknown rather than guess.
var conventionalCommitType = regexp.MustCompile(`^([A-Za-z]+)(\([^)]*\))?(!)?:\s`)

func classifyCommitType(title string) (kind string, breaking bool) {
	m := conventionalCommitType.FindStringSubmatch(title)
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), m[3] == "!"
}

// featureCommitTypes carries a user-facing change (what the owner's directive
// vocabulary calls "feat", "fix", "perf").
var featureCommitTypes = map[string]bool{"feat": true, "fix": true, "perf": true}

// maintenanceCommitTypes carry no behavior change a reader needs to review as
// news: documentation, tests, housekeeping, style, internal refactors, CI,
// and build-tooling commits.
var maintenanceCommitTypes = map[string]bool{
	"docs": true, "test": true, "chore": true, "style": true,
	"refactor": true, "ci": true, "build": true,
}

// ClassifySignificance derives the shared, additive `significance` wire
// field from an event's kind/title/ok -- the same projection `activity
// --json`, `--news-json`, and the MCP activity tool all read, so the
// classification can never drift between surfaces (Mission: m-5289c6cc).
//
// Deliberately conservative: an event this function cannot place with
// confidence (an unrecognized commit prefix, a check whose OK is nil) is
// left SignificanceNone rather than guessed into one of the three real
// buckets -- an empty field is honest; a wrong one is misleading.
func ClassifySignificance(kind, title string, ok *bool) string {
	switch kind {
	case KindCommit:
		ctype, breaking := classifyCommitType(title)
		switch {
		case breaking:
			return SignificanceFeature
		case featureCommitTypes[ctype]:
			return SignificanceFeature
		case maintenanceCommitTypes[ctype]:
			return SignificanceMaintenance
		default:
			return SignificanceNone
		}
	case KindCheck:
		if ok != nil && !*ok {
			return SignificanceAttention
		}
		// Defensive: a future "monitor down" event folded into the check
		// kind (internal/monitor has no activity-feed writer today) would
		// carry no `ok` detail we can rely on; catch it by title too.
		if strings.Contains(strings.ToLower(title), "down") {
			return SignificanceAttention
		}
		return SignificanceNone
	case KindRun, KindDeploy:
		if ok == nil {
			return SignificanceNone
		}
		if *ok {
			return SignificanceFeature
		}
		return SignificanceAttention
	default:
		return SignificanceNone
	}
}
