package snapshot

import (
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/lastaction"
	"github.com/CommandemAI/commandem/internal/project"
)

// mergeLastAction stamps each project's "last performed action" (LastAction +
// LastActionTime): the freshest of its last git commit and its last FINISHED
// agent run, formatted as a terse status ("committed <subject>" / "agent
// finished <task>" / "agent run failed"). Deterministic and cheap -- it reuses
// the git commit already fetched by the git source and ONE agent-store read; no
// new subprocess per tick. This is the data backbone for the sidebar's
// status/notification line; the on-device NL summary (LastActionSummary) is
// layered on top separately and cached.
func mergeLastAction(projects []project.Project) {
	// Index the most recent terminal run per project in one pass.
	type runAction struct {
		ts   time.Time
		text string
	}
	lastRun := map[string]runAction{}
	if as, _ := agents.LoadStore(); as != nil {
		for _, r := range as.ListRuns() {
			if r == nil || r.EndedAt.IsZero() {
				continue // only a FINISHED run is a past action
			}
			var text string
			switch r.Phase {
			case agents.Done, agents.Executed:
				text = "agent finished " + firstClause(r.Task)
			case agents.Failed, agents.Killed:
				text = "agent run failed"
			default:
				continue // running / queued / planned -> not a past action
			}
			text = strings.TrimSpace(text)
			if cur, ok := lastRun[r.Project]; !ok || r.EndedAt.After(cur.ts) {
				lastRun[r.Project] = runAction{ts: r.EndedAt, text: text}
			}
		}
	}

	for i := range projects {
		p := &projects[i]
		var bestTS time.Time
		var bestText string
		// Git commit (prefix-stripped so it reads as the action, not the grammar).
		if p.Git != nil && !p.Git.LastCommitTime.IsZero() && p.Git.LastCommitSubject != "" {
			bestTS = p.Git.LastCommitTime
			bestText = "committed " + stripConvPrefix(p.Git.LastCommitSubject)
		}
		// A newer finished agent run wins.
		if ra, ok := lastRun[p.Name]; ok && ra.text != "" && ra.ts.After(bestTS) {
			bestTS = ra.ts
			bestText = ra.text
		}
		if bestText != "" {
			p.LastAction = bestText
			ts := bestTS
			p.LastActionTime = &ts
			// On-device NL summary (cached; filled in the background only by a
			// long-lived opt-in process). Empty until summarized -> the sidebar
			// shows the deterministic action.
			p.LastActionSummary = lastaction.Summary(bestText)
		}
	}
}

// convPrefixRE matches a Conventional Commits "type(scope): " prefix.
var convPrefixRE = regexp.MustCompile(`^[a-zA-Z]+(\([^)]*\))?!?:\s+`)

// stripConvPrefix drops a "type(scope): " prefix so a commit subject reads as
// the action itself ("smart-reply chips..." not "feat(cli): smart-reply...").
func stripConvPrefix(s string) string {
	return strings.TrimSpace(convPrefixRE.ReplaceAllString(strings.TrimSpace(s), ""))
}

// firstClause keeps a task string terse: its first line/sentence, trimmed.
func firstClause(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\n.;"); i > 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
