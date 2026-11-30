package health

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// checkRoadmapNotes flags a Mission whose free-text note contradicts its own
// task states, so the Admiral and the owner are not misled by a note nobody
// updated. Deterministic string and date rules only; no model output.
//
// Three rules, all deliberately conservative (a missed contradiction costs a
// later look, a false alarm trains people to ignore the check):
//
//  1. Open claim on a done task: one sentence of the note names a DONE task
//     (its title, 8+ characters, or "task N" / "item N" / "step N" by 1-based
//     position) and says it is open, pending, or not started. A sentence that
//     also says done, closed, resolved or "no longer" is history, not a claim.
//  2. Everything done but the Mission is not: it has at least one task, every
//     task is done or skipped (at least one done), and its status is now or
//     next. A later or done Mission is never flagged.
//  3. Stale date: the note cites a YYYY-MM-DD date and the newest task
//     timestamp (Asked, AnsweredAt, AskExcerptAt) is more than
//     noteStaleMargin after the newest date the note cites. Only non-done
//     Missions are checked.
//
// Report-only, like roadmap_current: which side is right is a human call.
func checkRoadmapNotes(workingDir string) Result {
	r := Result{Name: "roadmap_notes"}
	m, err := registry.LoadManifest(workingDir)
	if err != nil || len(m.Missions) == 0 {
		r.Status = StatusSkip
		r.Message = "no [[mission]] roadmap to check notes of"
		return r
	}
	var found []string
	for i, ms := range m.Missions {
		for _, p := range missionNoteProblems(ms) {
			found = append(found, fmt.Sprintf("Mission %d (%s): %s", i+1, ms.Title, p))
		}
	}
	if len(found) == 0 {
		r.Status = StatusPass
		r.Message = "mission notes agree with their task states"
		return r
	}
	r.Status = StatusFail
	r.Message = strings.Join(found, "; ")
	r.FixHint = "update the Mission note or task states: `commandem roadmap <p> --set N --note \"...\"`"
	return r
}

// noteStaleMargin is how far task activity may run ahead of the newest date a
// note cites before the date counts as stale.
const noteStaleMargin = 7 * 24 * time.Hour

var (
	noteOpenWord = regexp.MustCompile(`(?i)\b(open|pending|not started|not yet (?:done|started)|todo|unfinished|outstanding)\b`)
	noteSettled  = regexp.MustCompile(`(?i)\b(done|closed|resolved|complete|completed|no longer|was open|were open|was pending)\b`)
	noteTaskRef  = regexp.MustCompile(`(?i)\b(?:task|item|step) #?(\d+)\b`)
	noteDate     = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2})\b`)
	noteSplit    = regexp.MustCompile(`[.;\n]+`)
)

func missionNoteProblems(ms registry.Mission) []string {
	var out []string
	note := strings.TrimSpace(ms.Note)
	status := strings.ToLower(strings.TrimSpace(ms.Status))

	if note != "" {
		seen := map[int]bool{}
		for _, sentence := range noteSplit.Split(note, -1) {
			low := strings.ToLower(sentence)
			if !noteOpenWord.MatchString(low) || noteSettled.MatchString(low) {
				continue
			}
			for ti, t := range ms.Tasks {
				if seen[ti] || t.TaskState() != registry.TaskStateDone {
					continue
				}
				title := strings.ToLower(strings.TrimSpace(t.Title))
				hit := len(title) >= 8 && strings.Contains(low, title)
				if !hit {
					for _, ref := range noteTaskRef.FindAllStringSubmatch(low, -1) {
						if n, err := strconv.Atoi(ref[1]); err == nil && n == ti+1 {
							hit = true
						}
					}
				}
				if hit {
					seen[ti] = true
					out = append(out, fmt.Sprintf("note calls task %d open but it is done", ti+1))
				}
			}
		}
	}

	if (status == "now" || status == "next") && len(ms.Tasks) > 0 {
		done, rest := 0, 0
		for _, t := range ms.Tasks {
			switch t.TaskState() {
			case registry.TaskStateDone:
				done++
			case registry.TaskStateSkip:
			default:
				rest++
			}
		}
		if done > 0 && rest == 0 {
			out = append(out, fmt.Sprintf("every task is done but the Mission is %s", status))
		}
	}

	if note != "" && status != "done" {
		var cited time.Time
		for _, d := range noteDate.FindAllString(note, -1) {
			if t, err := time.Parse("2006-01-02", d); err == nil && t.After(cited) {
				cited = t
			}
		}
		if !cited.IsZero() {
			var newest time.Time
			for _, t := range ms.Tasks {
				for _, s := range []string{t.Asked, t.AnsweredAt, t.AskExcerptAt} {
					if ts, err := time.Parse(time.RFC3339, s); err == nil && ts.After(newest) {
						newest = ts
					}
				}
			}
			if !newest.IsZero() && newest.Sub(cited) > noteStaleMargin {
				out = append(out, fmt.Sprintf("note cites %s but task activity runs to %s", cited.Format("2006-01-02"), newest.Format("2006-01-02")))
			}
		}
	}
	return out
}
