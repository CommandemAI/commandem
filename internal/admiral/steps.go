package admiral

// The Admiral's ask queue (Mission m-e35424b8; owner decision 2026-11-26): every
// owner step from every project is resolved through the Admiral, one at a time,
// and the answer is relayed to the lane that raised it. This file is the
// deterministic part: which steps wait, in what order, which one is next, what
// options they carry and the exact message the app posts. Nothing here calls a
// model; the app only renders and posts what Go decides.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/ownerask/stepnote"
	"github.com/CommandemAI/commandem/internal/rules"
)

// Step statuses on the queue.
const (
	StepPending  = "pending"  // not yet asked in the Admiral chat
	StepAsked    = "asked"    // posted in the Admiral chat, waiting for the owner
	StepAnswered = "answered" // the owner replied (a task step stays open for confirmation)
)

// StepMarkPrefix opens every owner-step post. It is matched by the answer
// detector (internal/sources/claude) so the post itself never counts as the
// owner's reply; keep the two in step.
const StepMarkPrefix = "[commandem owner step "

// RelayGrace is how long an answered step may wait for its relay to be
// delivered before T11 fires.
const RelayGrace = 10 * time.Minute

// maxOptions caps the options a step offers.
const maxOptions = 8

// StepRow is one queue row. Keys are additive-only.
type StepRow struct {
	ID              string           `json:"id"`
	Project         string           `json:"project"`
	TaskID          string           `json:"task_id"`
	MissionID       string           `json:"mission_id"`
	MissionTitle    string           `json:"mission_title,omitempty"`
	Title           string           `json:"title"`
	Note            string           `json:"note,omitempty"`
	Options         []string         `json:"options,omitempty"`
	Fields          []stepnote.Field `json:"fields,omitempty"`
	WhatHappensNext string           `json:"what_happens_next,omitempty"`
	NoteError       string           `json:"note_error,omitempty"`
	Kind            string           `json:"kind"`
	Asked           string           `json:"asked,omitempty"`
	Age             string           `json:"age,omitempty"`
	// Origin is the chat address of the lane that raised the step (the answer
	// goes back there), kept even after the step is re-anchored to the Admiral.
	Origin     string `json:"origin,omitempty"`
	AskedBy    string `json:"asked_by,omitempty"`
	Anchor     string `json:"anchor,omitempty"`
	Status     string `json:"status"`
	AnsweredAt string `json:"answered_at,omitempty"`
	// Message is the exact text the app posts for a pending step.
	Message string `json:"message"`
	// Stranded is set when the step's post reached the Admiral chat but was
	// never recorded as asked within the grace: the queue skips the step so
	// one unrecordable post cannot hold every other owner step. It says why.
	Stranded string `json:"stranded,omitempty"`
	// Incomplete is set on a pending step that carries no options and no note:
	// the owner would see only a title with nothing to choose or confirm. It is
	// never posted; the Admiral returns it to the raising lane (ReturnMessage)
	// and says so here. Additive.
	Incomplete string `json:"incomplete,omitempty"`
	// Stale is set on a pending step the Admiral will not ask on its own: filed
	// over 14 days ago, or its project has had no commit or chat for 14 days.
	// The step stays open and listed; this says why it is not asked. Additive.
	Stale string `json:"stale,omitempty"`
	// Unpostable is the plain reason the Resolve with Admiral button cannot
	// post this step now (already asked or answered, unreadable note, nothing
	// to show). Empty means it can be posted. The app renders it. Additive.
	Unpostable string `json:"unpostable,omitempty"`
}

// unpostableReason says why an explicit "Resolve with Admiral" click on this
// row cannot post it. A stale step is postable: the owner chose it.
func unpostableReason(r StepRow) string {
	const p = "Step not postable: "
	switch {
	case r.Status == StepAsked:
		return p + "it was already asked in the Admiral chat. Reply there."
	case r.Status == StepAnswered:
		return p + "it is already answered."
	case r.NoteError != "":
		return p + "its note could not be read."
	case r.Incomplete != "":
		return p + "it has no options or note to show."
	case r.Stranded != "":
		return p + "its post is already in the Admiral chat."
	case strings.TrimSpace(r.Message) == "":
		return p + "there is nothing to post."
	}
	return ""
}

// IncompleteNote is the visible reason an empty step is held back.
const MalformedOptionsNote = "advertised choices could not be parsed; returned to the lane to supply an options block"

const IncompleteNote = "no options and no note; held back from the owner and returned to the lane that raised it to add options or a note"

// MaxReturns bounds how often an empty step is sent back to its lane.
const MaxReturns = 2

// ReturnMessage is the note the raising lane receives for an empty step.
func ReturnMessage(r StepRow) string {
	if r.Incomplete == MalformedOptionsNote {
		return fmt.Sprintf("Your owner step was not shown because its advertised choices could not be parsed.\nStep: %s (%s, %s)\nAdd a fenced options block, then it can reach the owner.", oneLine(r.Title), r.Project, r.TaskID)
	}

	return fmt.Sprintf("Your owner step was not shown to the owner because it has no options and no note.\nStep: %s (%s, %s)\nAdd options (an options block) or a note saying what you need, with: commandem roadmap <project> --set N --task-note <task> ... , then it reaches the owner.",
		oneLine(r.Title), r.Project, r.TaskID)
}

// isIncomplete reports a step the owner could not act on: nothing to choose
// from and nothing explaining it.
func isIncomplete(note stepnote.StepNote, options []string) bool {
	return strings.TrimSpace(note.Text) == "" && len(note.Fields) == 0 && note.WhatHappensNext == "" && len(options) == 0
}

// StepQueue is the ordered ask queue. NextID names the one pending step to post
// now; it is empty while a DECISION is awaiting the owner's answer. An asked
// task never holds the queue: tasks (sign-ups, uploads) take days, and counting
// them kept every later decision from ever being asked (2026-11-27). Awaiting
// counts the asked, unanswered decisions only.
type StepQueue struct {
	Count    int       `json:"count"`
	Awaiting int       `json:"awaiting"`
	NextID   string    `json:"next_id,omitempty"`
	Steps    []StepRow `json:"steps"`
}

// BuildStepQueue orders steps (oldest first, an unknown age last; decision
// before task at the same age; then project and task id) and marks each with a
// status. A step asked in the Admiral chat whose chat cannot be read does not
// hold the queue: it would block every other step for good.
func BuildStepQueue(steps []rules.OwnerStep, now time.Time, handle string) StepQueue {
	return BuildStepQueueWith(steps, now, handle, nil)
}

// StrandedPost reports when a pending step's post last reached the Admiral
// chat, and whether it did. It is consulted only for the step that would be
// asked next, so a caller may read a transcript inside it.
type StrandedPost func(StepRow) (time.Time, bool)

// StrandedNote is the visible reason a step was skipped.
func StrandedNote(postedAt time.Time, now time.Time) string {
	return "posted to the Admiral chat " + now.Sub(postedAt).Round(time.Minute).String() +
		" ago but never recorded as asked; skipped so the other owner steps continue (record it with `commandem admiral asked`)"
}

// BuildStepQueueWith is BuildStepQueue with a bounded retry: a pending step
// whose post is already in the Admiral chat for longer than the stranded grace
// stays out of NextID (and carries a Stranded note) instead of holding the
// whole queue forever.
func BuildStepQueueWith(steps []rules.OwnerStep, now time.Time, handle string, stranded StrandedPost) StepQueue {
	return BuildStepQueueActive(steps, now, handle, stranded, nil)
}

// BuildStepQueueActive is BuildStepQueueWith plus the stale filter: lastActivity
// returns a project's newest commit or chat time (zero when unknown). It is
// consulted only for pending steps that are not already stale by age.
func BuildStepQueueActive(steps []rules.OwnerStep, now time.Time, handle string, stranded StrandedPost, lastActivity func(project string) time.Time) StepQueue {
	ord := append([]rules.OwnerStep(nil), steps...)
	sort.SliceStable(ord, func(i, j int) bool {
		a, b := ord[i], ord[j]
		if (a.Asked == "") != (b.Asked == "") {
			return a.Asked != ""
		}
		if a.Asked != b.Asked {
			return a.Asked < b.Asked
		}
		if ka, kb := a.StepKind == rules.StepKindDecision, b.StepKind == rules.StepKindDecision; ka != kb {
			return ka
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.TaskID < b.TaskID
	})
	q := StepQueue{Steps: make([]StepRow, 0, len(ord))}
	for _, s := range ord {
		r := StepRow{
			ID: s.ID(), Project: s.Project, TaskID: s.TaskID, MissionID: s.MissionID, MissionTitle: s.MissionTitle,
			Title: s.Title, Kind: rules.NormalizeStepKind(s.StepKind),
			Asked: s.Asked, Age: s.Age(now), AskedBy: s.AskedBy, Anchor: s.Anchor, AnsweredAt: s.AnsweredAt,
			Status: StepPending, Origin: s.ChatSession,
		}
		if s.AskedBy == rules.AskedByAdmiral {
			r.Origin = s.OrigChatSession
			switch {
			case s.AnsweredAt != "":
				r.Status = StepAnswered
			default:
				r.Status = StepAsked
				if s.AnswerStatus != rules.AnswerStatusUnreadable && r.Kind == rules.StepKindDecision {
					q.Awaiting++
				}
			}
		} else if s.AnsweredAt != "" {
			r.Status = StepAnswered
		}
		note, err := stepnote.Parse(s.Note)
		if err != nil {
			r.NoteError = err.Error()
		} else {
			r.Note = s.Note
			r.Fields, r.WhatHappensNext = note.Fields, note.WhatHappensNext
			r.Options = ParseOptions(note.Text)
			r.Message = stepMessage(r, handle, note.Text)
			if r.Status == StepPending && isIncomplete(note, r.Options) {
				r.Incomplete = IncompleteNote
			}
			if r.Status == StepPending && r.Kind == rules.StepKindDecision && strings.Contains(strings.ToLower(note.Text), "options") && len(MatchOptions(note.Text)) == 0 {
				r.Incomplete = MalformedOptionsNote
			}
			if r.Status == StepPending {
				r.Stale = rules.OwnerStepStaleReason(s, time.Time{}, now)
				if r.Stale == "" && lastActivity != nil {
					r.Stale = rules.OwnerStepStaleReason(s, lastActivity(s.Project), now)
				}
			}
		}
		q.Steps = append(q.Steps, r)
	}
	q.Count = len(q.Steps)
	if q.Awaiting == 0 {
		for i, r := range q.Steps {
			if r.Status != StepPending || r.NoteError != "" || r.Incomplete != "" || r.Stale != "" {
				continue
			}
			if stranded != nil {
				if at, ok := stranded(r); ok && !at.IsZero() && now.Sub(at) > rules.AdmiralStrandedAskGrace {
					q.Steps[i].Stranded = StrandedNote(at, now)
					continue
				}
			}
			q.NextID = r.ID
			break
		}
	}
	for i := range q.Steps {
		q.Steps[i].Unpostable = unpostableReason(q.Steps[i])
	}
	return q
}

// StepMessage is the text the app posts into the Admiral chat for one step. It
// opens with the @ handle (so it routes like any turn typed in the tab) and the
// step marker, tells the Admiral to show it to the owner as written and wait,
// and carries the options as a fenced block the chat renders as chips.
func StepMessage(r StepRow, handle string) string {
	note, err := stepnote.Parse(r.Note)
	if err != nil {
		return ""
	}
	r.Fields, r.WhatHappensNext = note.Fields, note.WhatHappensNext
	if note.WhatHappensNext != "" {
		r.Options = ParseOptions(note.Text)
	}
	return stepMessage(r, handle, note.Text)
}

// stepMessage composes the post. It carries no "@name" mention: the app sends
// it into the Admiral chat, which addresses the agent itself, and a leading "@"
// would only be a second routing hint (Mission m-dba62cfd). handle stays in the
// signature for callers; the answer-detection marker opens the text.
func stepMessage(r StepRow, handle, prose string) string {
	_ = handle
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s] Owner step from %s: %s\n\n", StepMarkPrefix, r.TaskID, r.Project, oneLine(r.Title))
	b.WriteString("Show this step to the owner as written, with its options, and wait for their reply. Do not answer for them and do not act on it yourself; the app relays the reply to the lane that asked.\n\n")
	meta := []string{"Project: " + r.Project}
	if r.MissionTitle != "" {
		meta = append(meta, "Mission: "+oneLine(r.MissionTitle))
	}
	meta = append(meta, "Kind: "+r.Kind)
	if r.Age != "" {
		meta = append(meta, "Waiting: "+r.Age)
	}
	b.WriteString(strings.Join(meta, " | "))
	b.WriteString("\n")
	options := ""
	if len(r.Options) > 0 {
		options = "\n```options\n" + strings.Join(r.Options, "\n") + "\n```\n"
	}
	remaining := stepnote.MaxStepNoteMessageBytes
	typed := stepnote.RenderStepFields(r.Fields, r.WhatHappensNext)
	if typed != "" {
		// Post complete copy and option blocks before any clipped prose.
		b.WriteString("\n" + typed + "\n")
		b.WriteString(options)
		options = ""
		remaining -= len(typed) + 2
	}
	if note := boundedStepProse(prose, remaining, typed != ""); note != "" {
		b.WriteString("\n" + note + "\n")
	}
	b.WriteString(options)
	return strings.TrimRight(b.String(), "\n")
}

func boundedStepProse(prose string, remaining int, typed bool) string {
	note := strings.TrimSpace(stripOptionBlock(prose))
	if len(note) <= remaining {
		return note
	}
	const ellipsis = "..."
	if !typed {
		return note[:remaining] + ellipsis
	}
	if remaining <= len(ellipsis) {
		return ""
	}
	return strings.ToValidUTF8(note[:remaining-len(ellipsis)], "") + ellipsis
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ParseOptions reads suggested answers from a step note: a fenced options block,
// else the bullets or numbered lines under an "Options:" heading. Bullets with
// no such heading are prose, never options. Blank and repeated lines drop, and
// at most maxOptions are kept.
func ParseOptions(note string) []string {
	lines := strings.Split(note, "\n")
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for _, o := range out {
			if o == s {
				return
			}
		}
		if len(out) < maxOptions {
			out = append(out, s)
		}
	}
	for i := 0; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "```options") {
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				add(lines[i])
			}
			return out
		}
	}
	// Inline pipe choices share the same display and answer vocabulary.
	if i := strings.Index(strings.ToLower(note), "options:"); i >= 0 {
		rest := strings.SplitN(note[i+len("options:"):], "\n", 2)[0]
		for _, stop := range []string{"next step:", "what happens next:"} {
			if j := strings.Index(strings.ToLower(rest), stop); j >= 0 {
				rest = rest[:j]
			}
		}
		if strings.Contains(rest, "|") {
			for _, item := range strings.Split(rest, "|") {
				add(strings.TrimRight(strings.TrimSpace(item), "."))
			}
			return out
		}
	}
	for i := 0; i < len(lines); i++ {
		if !strings.EqualFold(strings.TrimSpace(lines[i]), "options:") {
			continue
		}
		for i++; i < len(lines); i++ {
			item, ok := listItem(lines[i])
			if !ok {
				if strings.TrimSpace(lines[i]) == "" && len(out) == 0 {
					continue
				}
				break
			}
			add(item)
		}
		return out
	}
	return nil
}

var inlineOptionMark = regexp.MustCompile(`\(\d+\)\s*`)

// MatchOptions is the option list the answer detector matches a reply against:
// ParseOptions, else the inline form agents write in prose, "Options: (1)
// recommended: do X; (2) do Y; (3) do Z." A leading "recommended:" label and a
// trailing "(recommended)" are dropped. It never changes what is posted.
func MatchOptions(note string) []string {
	if out := ParseOptions(note); len(out) > 0 {
		return out
	}
	i := strings.Index(strings.ToLower(note), "options:")
	if i < 0 {
		return nil
	}
	rest := note[i+len("options:"):]
	if j := strings.Index(strings.ToLower(rest), "what happens next:"); j >= 0 {
		rest = rest[:j]
	}
	marks := inlineOptionMark.FindAllStringIndex(rest, -1)
	var out []string
	for k, m := range marks {
		end := len(rest)
		if k+1 < len(marks) {
			end = marks[k+1][0]
		}
		opt := strings.TrimSpace(strings.Trim(strings.TrimSpace(rest[m[1]:end]), ";."))
		if lower := strings.ToLower(opt); strings.HasPrefix(lower, "recommended:") {
			opt = strings.TrimSpace(opt[len("recommended:"):])
		}
		opt = strings.TrimSpace(strings.TrimSuffix(opt, "(recommended)"))
		if opt != "" && len(out) < maxOptions {
			out = append(out, opt)
		}
	}
	return out
}

// listItem strips a "- ", "* ", "1. " or "1) " marker.
func listItem(line string) (string, bool) {
	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
		return strings.TrimSpace(t[2:]), true
	}
	n := 0
	for n < len(t) && t[n] >= '0' && t[n] <= '9' {
		n++
	}
	if n > 0 && n+1 < len(t) && (t[n] == '.' || t[n] == ')') && t[n+1] == ' ' {
		return strings.TrimSpace(t[n+2:]), true
	}
	return "", false
}

// stripOptionBlock removes a fenced options block and an "Options:" list from
// the note, since the post carries them as one fenced block.
func stripOptionBlock(note string) string {
	lines := strings.Split(note, "\n")
	var keep []string
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "```options") {
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
			}
			continue
		}
		if strings.EqualFold(t, "options:") {
			j := i + 1
			for j < len(lines) {
				if _, ok := listItem(lines[j]); ok || (strings.TrimSpace(lines[j]) == "" && j == i+1) {
					j++
					continue
				}
				break
			}
			i = j - 1
			continue
		}
		keep = append(keep, lines[i])
	}
	return strings.Join(keep, "\n")
}
