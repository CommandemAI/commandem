// Package nextitem is the pure ordering, wraparound and wording logic behind
// "walk what is waiting on me, one keypress at a time" (`commandem inbox
// --next` and the app's next-item shortcut).
//
// It adds no data source. Its inputs are the rows `commandem inbox` and
// `commandem stalled` already produce; it only merges them, keeps their
// existing order, picks the item after a cursor (wrapping), and words the
// "2 of 7: why" line. Navigation only: nothing here approves, dismisses or
// runs anything.
package nextitem

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/runreview"
)

// Stalled-session tiers. These MIRROR rules.Urgency (stalled 90, idle after
// reply 85) so a stalled session slots into the inbox ranking exactly where
// the attention view already puts it. rules.Urgency and the inbox tiers are
// not changed by this package.
const (
	UrgencyStalledAgentSilent = 90
	UrgencyStalledIdleReply   = 85
)

// Reason kinds. A closed set: the app renders the text and may key on the kind.
const (
	ReasonWaitingOnYou  = "waiting_on_you"  // a decision is queued for you
	ReasonAgentSilent   = "agent_silent"    // you spoke last; the agent went quiet
	ReasonStoppedMidJob = "stopped_mid_job" // the agent finished a step and nothing moved
	ReasonUnknown       = "unknown"         // the data cannot say why
)

// Tiers. The order is the HOME order for this list only (owner decision
// 2026-11-04): decisions first, then blocked or failed runs, stalled sessions,
// things to review, failing checks. A failed run deliberately outranks a PR
// review and a stalled session here. rules.Urgency and the inbox's own tiers
// are not changed; Urgency only orders rows WITHIN a tier. Killed runs are
// never listed.
const (
	TierDecide  = "decide"  // tool approvals, plans awaiting approval
	TierBlocked = "blocked" // agent stopped and asked, or a run failed
	TierStalled = "stalled" // a session went quiet
	TierReview  = "review"  // PRs, finished runs, conflicts, due reminders
	TierCheck   = "check"   // a project with failing checks
)

var tierRank = map[string]int{TierDecide: 0, TierBlocked: 1, TierStalled: 2, TierReview: 3, TierCheck: 4}

// InboxTier places an inbox row. ok is false for rows the walk leaves out
// (killed). detail is the row's detail line; a failed run's starts "failed".
func InboxTier(kind, detail string) (tier string, ok bool) {
	switch kind {
	case "approval", "plan":
		return TierDecide, true
	case "blocked":
		return TierBlocked, true
	case "run":
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(detail)), "failed") {
			return TierBlocked, true
		}
		return TierReview, true
	case "killed":
		return "", false
	default: // review, conflict, reminder, anything new
		return TierReview, true
	}
}

// Item is one thing waiting on the owner.
type Item struct {
	Failure *runreview.Failure `json:"failure,omitempty"`
	Count   int                `json:"count,omitempty"`
	RunIDs  []string           `json:"run_ids,omitempty"`

	ID         string `json:"id"`
	Source     string `json:"source"` // "inbox" | "stalled"
	Kind       string `json:"kind"`   // inbox kind, "stalled" or "check"
	Tier       string `json:"tier"`   // see the Tier consts; the walk's order
	Project    string `json:"project"`
	Urgency    int    `json:"urgency"`
	Reason     string `json:"reason"`
	ReasonKind string `json:"reason_kind"`
	Age        string `json:"age,omitempty"`
	// Detail is the bounded, redacted preview of what is asked (an approval's
	// command). It is kept out of Reason so the one-line toast never shows
	// command text.
	Detail string `json:"detail,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Action string `json:"action,omitempty"`
	URL    string `json:"url,omitempty"`
	Node   string `json:"node,omitempty"`
	// Category groups rows the app lays out in their own section; today only
	// (owner request) (owner steps). Additive; absent for every other row.
	Category string `json:"category,omitempty"`
	// The remaining fields are additive owner-step and Go-to-chat data: the
	// Mission the step belongs to, its note (steps, link or command), and the
	// chat session plus transcript message that asks. For a waiting chat row
	// ChatSession and Anchor name the session and the last asking message.
	MissionID    string `json:"mission_id,omitempty"`
	MissionTitle string `json:"mission_title,omitempty"`
	Note         string `json:"note,omitempty"`
	ChatSession  string `json:"chat_session,omitempty"`
	Anchor       string `json:"anchor,omitempty"`
	// Additive owner-step data: the saved asking message (redacted, capped)
	// and why the anchor could not be resolved to a concrete message.
	AskExcerpt   string `json:"ask_excerpt,omitempty"`
	AskExcerptAt string `json:"ask_excerpt_at,omitempty"`
	// Owner-step answer state (additive): the step kind (decision or task) and
	// the owner's reply in the asking chat. A task step that is answered stays
	// listed so the app can offer a one-click Done.
	StepKind      string   `json:"step_kind,omitempty"`
	AnsweredAt    string   `json:"answered_at,omitempty"`
	AnswerExcerpt string   `json:"answer_excerpt,omitempty"`
	AnchorNote    string   `json:"anchor_note,omitempty"`
	AnswerStatus  string   `json:"answer_status,omitempty"`
	AnswerNote    string   `json:"answer_note,omitempty"`
	Question      string   `json:"question,omitempty"`
	Options       []string `json:"options,omitempty"`
}

// WithAsked returns the row carrying what the waiting chat asks: the question's
// first line and any options (chips in the app, which only draft them).
func (it Item) WithAsked(question string, options []string) Item {
	it.Question, it.Options = question, options
	return it
}

// Merge orders rows by tier (the Home order), then by urgency, highest first.
// The sort is stable and inbox rows come first in the input, so inside a tier
// the inbox's own order (risk, then newest) is untouched and an inbox row beats
// another source's row of equal urgency. A row with an unknown tier sorts last.
func Merge(inbox, others []Item) []Item {
	out := make([]Item, 0, len(inbox)+len(others))
	out = append(out, inbox...)
	out = append(out, others...)
	rank := func(it Item) int {
		if r, ok := tierRank[it.Tier]; ok {
			return r
		}
		return len(tierRank)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank(out[i]), rank(out[j]); ri != rj {
			return ri < rj
		}
		if out[i].Urgency != out[j].Urgency {
			return out[i].Urgency > out[j].Urgency
		}
		return out[i].ID < out[j].ID // last tie-break: the order never flickers
	})
	return out
}

// FoldChecks adds failing-check rows to an already merged list. A project that
// already has a higher-ranked row keeps that one row and its reason gains
// "also N checks failing"; otherwise the check row stands alone, in its tier.
// The result is re-merged so order stays tier-then-urgency.
func FoldChecks(rows, checks []Item) []Item {
	out := append([]Item(nil), rows...)
	var alone []Item
	for _, c := range checks {
		folded := false
		for i := range out {
			if out[i].Project == c.Project && out[i].Tier != TierCheck {
				out[i].Reason += "; also " + strings.ToLower(strings.TrimSpace(c.Reason))
				folded = true
				break
			}
		}
		if !folded {
			alone = append(alone, c)
		}
	}
	return Merge(out, alone)
}

// CheckReason words a project's failing checks: "2 checks failing". n is the
// number of unacknowledged failing checks; 0 means the project reports a
// failure without a per-check breakdown.
func CheckReason(n int) string {
	switch {
	case n <= 0:
		return "checks failing"
	case n == 1:
		return "1 check failing"
	default:
		return fmt.Sprintf("%d checks failing", n)
	}
}

// PRReason words the one fleet-wide pull-request row.
func PRReason(n int) string {
	if n == 1 {
		return "1 pull request to review"
	}
	return fmt.Sprintf("%d pull requests to review", n)
}

// After returns the item following afterID in items, wrapping from the last
// back to the first. An empty afterID, or one no longer in the list (the item
// was resolved meanwhile), starts at the first item. index is 1-based. ok is
// false only when items is empty.
func After(items []Item, afterID string) (item Item, index, total int, ok bool) {
	total = len(items)
	if total == 0 {
		return Item{}, 0, 0, false
	}
	pos := 0
	if afterID != "" {
		for i, it := range items {
			if it.ID == afterID {
				pos = (i + 1) % total
				break
			}
		}
	}
	return items[pos], pos + 1, total, true
}

// Source status values for a gather.
const (
	SourceOK    = "ok"
	SourceError = "error"
)

// Source reports whether one input to the list could be read. A failed source
// means the list may be incomplete; a consumer must not read "no rows" as
// "nothing is waiting" when any source is in error.
type Source struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
	Error  string `json:"error,omitempty"`
}

// Failed returns the names of sources in error, sorted.
func Failed(sources map[string]Source) []string {
	out := []string{}
	for name, s := range sources {
		if s.Status == SourceError {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// LineFor is Line, but honest about sources that could not be read: an empty
// list with a failed source says what could not be checked instead of
// "Nothing is waiting on you.", and a non-empty one appends it.
func LineFor(index, total int, reason string, failed []string) string {
	if len(failed) == 0 {
		return Line(index, total, reason)
	}
	list := strings.Join(failed, ", ")
	if total == 0 {
		return "Nothing found, but couldn't check: " + list + "."
	}
	return Line(index, total, reason) + " (couldn't check: " + list + ")"
}

// Line is the small status line: "2 of 7: why". With nothing waiting it says
// so plainly.
func Line(index, total int, reason string) string {
	if total == 0 {
		return "Nothing is waiting on you."
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "reason unknown"
	}
	return fmt.Sprintf("%d of %d: %s", index, total, reason)
}

// InboxReason words an inbox row's reason from fields it already carries.
// kind is the inbox kind, title the row's own title (a task, a tool, a PR),
// detail its detail line (a failed run's starts "failed"). Wording says
// "waiting on you", never that the item is still unresolved: dismissals are
// app-local today, so a cleared item may still be listed.
func InboxReason(kind, title, detail, age string) (reason, reasonKind string) {
	title = strings.TrimSpace(title)
	var lead string
	switch kind {
	case "approval":
		lead = "waiting on your approval"
	case "plan":
		lead = "plan waiting for your approval"
	case "blocked":
		lead = "agent stopped and asked for you"
	case "review":
		lead = "PR waiting for your review"
	case "run":
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(detail)), "failed") {
			lead = "run failed"
		} else {
			lead = "run finished, needs your review"
		}
	case "conflict":
		lead = "roadmap sync conflict needs a decision"
	case "reminder":
		lead = "reminder is due"
	case "owner_step":
		lead = "only you can do this"
	default:
		return joinAge(title, age), ReasonUnknown
	}
	if title != "" {
		lead += ": " + title
	}
	return joinAge(lead, age), ReasonWaitingOnYou
}

// StalledReason words a stalled session's reason from the session state the
// stall detector already computes. state is rules.SessionState's value
// ("waiting_on_agent" | "idle_after_reply" | ""), idle the formatted idle time.
// A session whose state is not stamped (every non-claude row) is "unknown":
// the data records that it went quiet, not why.
func StalledReason(state, idle string) (reason, reasonKind string) {
	switch state {
	case "waiting_on_agent":
		return joinIdle("quiet mid-task: you spoke last and the agent went silent", idle), ReasonAgentSilent
	case "idle_after_reply":
		return joinIdle("stopped mid-job: the agent finished a step and nothing moved", idle), ReasonStoppedMidJob
	default:
		return joinIdle("session went quiet; cause unknown", idle), ReasonUnknown
	}
}

// AskedReason words a session whose last reply asks the owner something (a
// question, an options block, or a turn that ended early).
func AskedReason(idle string) string {
	return joinIdle("the agent asked you something and is waiting for your answer", idle)
}

// StalledUrgency maps a session state onto the mirrored rules.Urgency tier.
// A row with no state is ranked with idle-after-reply, the lower stalled tier.
func StalledUrgency(state string) int {
	if state == "waiting_on_agent" {
		return UrgencyStalledAgentSilent
	}
	return UrgencyStalledIdleReply
}

func joinAge(s, age string) string {
	if age = strings.TrimSpace(age); age != "" {
		return s + " (" + age + ")"
	}
	return s
}

func joinIdle(s, idle string) string {
	if idle = strings.TrimSpace(idle); idle != "" {
		return s + " (idle " + idle + ")"
	}
	return s
}
