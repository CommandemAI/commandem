package ownerask

// Answer detection for owner steps (owner decision 2026-11-25): a decision step
// closes on the owner's reply in the chat that asked, a task step is only
// marked answered. Everything here is deterministic and read-only on the
// transcript; the result lives in a support-dir sidecar (answers.go), never in
// the repo, so a daemon read cannot dirty a checkout.

import (
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Why codes for AnswerResult.Note.
const (
	NoteNoConcreteAnchor = "anchor_not_concrete"
	NoteAnchorNotFound   = "anchor_not_found"
	NoteNoAnswerYet      = "no_answer_yet"
	NoteUnchanged        = "transcript_unchanged"
)

// UnreadableNote reports whether a Note means the step cannot close by itself
// (the chat or the asking message could not be read), as opposed to simply
// waiting for a reply.
func UnreadableNote(n string) bool {
	switch n {
	case NoteAnchorNotFound, NoteSessionUnknown, NoteNoTranscript, NoteUnsupported, NoteNoChat:
		return true
	}
	return false
}

// AnswerOptions describes one step to check.
type AnswerOptions struct {
	ChatRef     string // agent@lane address, or a bare Claude session id
	WorkingDir  string
	Anchor      string // "uuid:<id>" of the asking message
	PrivacyMode string // COMMANDEM_PRIVACY_MODE; text is kept only for "standard"
	// PrevSize is the transcript size at the previous unanswered check. A file
	// of the same size cannot hold a new reply, so the read is skipped.
	PrevSize int64
	Now      time.Time
	// TaskID is this step's id; a reply that names it answers this step even
	// when a newer step in the same chat was asked in between.
	TaskID string
	// OtherAnchors are the anchors of the other open steps in the same chat. A
	// reply belongs to the most recent open step whose anchor precedes it (the
	// one the owner was looking at), so a reply after another anchor is not
	// this step's, unless it names this step.
	OtherAnchors []string
	// TaskStep marks a task-kind step. A task step is answered only by one of
	// its Options or an explicit done phrase (TaskReplyCompletes), or by a
	// reply that names it; the owner's other messages in the same chat are not
	// answers (2026-11-27). A decision step keeps closing on any reply.
	TaskStep bool
	// DecisionStep marks a decision step that has Options: it closes only on a
	// reply matching one of them (ReplyMatchesOption) or naming the step, never
	// on unrelated text (2026-11-27: a message about the panel size closed an
	// unanswered pill decision). A decision with no options keeps closing on
	// any reply, because nothing else can be matched.
	DecisionStep bool
	Options      []string
}

// AnswerResult is the outcome of one check. Size is the transcript size seen
// (0 when no transcript was read).
type AnswerResult struct {
	Answered   bool
	AnsweredAt string
	Excerpt    string
	Size       int64
	Note       string
}

// FindAnswer returns the first owner (user) message after the anchor message in
// the step's chat transcript, reading one bounded tail window. It never fails:
// every failure is a Note.
func FindAnswer(o AnswerOptions) AnswerResult {
	if !strings.HasPrefix(o.Anchor, AnchorPrefix) || len(o.Anchor) == len(AnchorPrefix) {
		return AnswerResult{Note: NoteNoConcreteAnchor}
	}
	uuid := strings.TrimPrefix(o.Anchor, AnchorPrefix)
	if strings.TrimSpace(o.ChatRef) == "" {
		return AnswerResult{Note: NoteNoChat}
	}
	agent, sid := lookup(o.ChatRef)
	if sid == "" {
		return AnswerResult{Note: NoteSessionUnknown}
	}
	if agent != "claude" {
		return AnswerResult{Note: NoteUnsupported}
	}
	path, ok := claude.SessionPath(o.WorkingDir, sid)
	if !ok {
		return AnswerResult{Note: NoteNoTranscript}
	}
	var size int64
	if st, err := os.Stat(path); err == nil {
		size = st.Size()
		if o.PrevSize > 0 && size == o.PrevSize {
			return AnswerResult{Size: size, Note: NoteUnchanged}
		}
	}
	turns, err := claude.VisibleTranscriptTail(path, 0, tailBytes)
	if err != nil {
		return AnswerResult{Note: NoteNoTranscript}
	}
	at := -1
	for i, t := range turns {
		if t.UUID == uuid {
			at = i
			break
		}
	}
	if at < 0 {
		return AnswerResult{Size: size, Note: NoteAnchorNotFound}
	}
	// Positions of the other open steps' anchors after this one in the window.
	limit := len(turns)
	for _, oa := range o.OtherAnchors {
		ou := strings.TrimPrefix(oa, AnchorPrefix)
		if ou == "" || ou == uuid {
			continue
		}
		for i := at + 1; i < limit; i++ {
			if turns[i].UUID == ou {
				limit = i
				break
			}
		}
	}
	for i, t := range turns[at+1:] {
		// Only the owner's own typed turns answer: operator notes, announces,
		// task notifications, meta lines and compaction text are injected.
		if t.Role != "user" || t.Injected || strings.TrimSpace(t.Text) == "" {
			continue
		}
		if o.TaskStep && !namesStep(t.Text, o.TaskID) && !TaskReplyCompletes(t.Text, o.Options) {
			continue
		}
		if o.DecisionStep && len(o.Options) > 0 && !namesStep(t.Text, o.TaskID) && !ReplyMatchesOption(t.Text, o.Options) {
			continue
		}
		if at+1+i >= limit && !namesStep(t.Text, o.TaskID) {
			continue
		}
		when := t.TS
		if when.IsZero() {
			when = o.Now
		}
		if when.IsZero() {
			when = time.Now()
		}
		res := AnswerResult{Answered: true, AnsweredAt: when.UTC().Format(time.RFC3339), Size: size}
		if o.PrivacyMode == "standard" {
			res.Excerpt = answerExcerpt(t.Text)
		} else {
			res.Note = NotePrivacy
		}
		return res
	}
	return AnswerResult{Size: size, Note: NoteNoAnswerYet}
}

// answerExcerpt redacts, then keeps the HEAD of the reply (an answer leads with
// its verdict), capped at a quarter of the ask excerpt.
func answerExcerpt(text string) string {
	red, _ := secrets.Redact(strings.TrimSpace(text))
	const maxAnswer = MaxExcerptBytes / 4
	if len(red) <= maxAnswer {
		return red
	}
	cut := red[:maxAnswer]
	for len(cut) > 0 && cut[len(cut)-1]&0xC0 == 0x80 {
		cut = cut[:len(cut)-1]
	}
	return cut + "..."
}

// namesStep reports whether a reply explicitly names the step by its task id.
func namesStep(text, taskID string) bool {
	return taskID != "" && strings.Contains(strings.ToLower(text), strings.ToLower(taskID))
}

// donePhrases are explicit "I did it" replies to a task step, matched as whole
// word runs inside a short reply.
var donePhrases = []string{
	"done", "finished", "completed", "complete", "all set", "did it", "i did it",
	"taken care of", "handled", "all done", "i've done it", "ive done it", "i have done it",
	"it's done", "its done", "i'm done", "im done",
}

// maxCompletionWords bounds how long a reply may be and still count: a long
// message that happens to contain "done" is conversation, not a completion.
const maxCompletionWords = 12

// ReplyMatchesOption reports whether an owner reply picks one of a step's
// options: it equals one, starts with one, briefly mentions one, or is the
// leading part of one (the owner typed "Drop the brand when cramped" for the
// longer option). A very short option such as "Yes" or "No" matches only a
// reply of at most three words that starts with it, so "no idea what size"
// does not pick "No".
func ReplyMatchesOption(text string, options []string) bool {
	norm := normalizeReply(stripSummonPrefix(text))
	if norm == "" {
		return false
	}
	words := strings.Fields(norm)
	for _, o := range options {
		opt := normalizeReply(o)
		if opt == "" {
			continue
		}
		if norm == opt {
			return true
		}
		if len([]rune(opt)) < 4 {
			if len(words) <= 3 && words[0] == opt {
				return true
			}
			continue
		}
		if strings.HasPrefix(norm, opt+" ") ||
			(strings.Contains(" "+norm+" ", " "+opt+" ") && len(words) <= maxCompletionWords) ||
			(len(words) >= 2 && len([]rune(norm)) >= 12 && strings.HasPrefix(opt, norm)) ||
			wordsCovered(words, opt) {
			return true
		}
	}
	return false
}

// summonPrefix is the wrapper the app puts on a turn addressed to a named
// agent ("Use the commander subagent to handle this request:"); the owner's
// words follow it.
var summonPrefix = regexp.MustCompile(`(?is)^\s*use the [a-z0-9_-]+ subagent to handle this request:\s*`)

func stripSummonPrefix(text string) string { return summonPrefix.ReplaceAllString(text, "") }

// fillerWords carry no choice: a reply is judged on the words left.
var fillerWords = map[string]bool{
	"the": true, "a": true, "an": true, "to": true, "and": true, "or": true, "of": true, "on": true, "in": true,
	"with": true, "so": true, "my": true, "i": true, "it": true, "is": true, "for": true, "that": true,
	"as": true, "be": true, "we": true, "you": true, "me": true, "please": true, "yes": true, "ok": true,
	"recommended": true, "option": true,
}

// wordsCovered reports whether a reply is the option said in other words: at
// least three of its content words, and 70 percent of them, appear in the
// option. The chip label the owner taps is often a shortened form of the note's
// option text, so exact text cannot be required.
func wordsCovered(replyWords []string, option string) bool {
	in := map[string]bool{}
	for _, w := range strings.Fields(option) {
		in[w] = true
	}
	content, hit := 0, 0
	for _, w := range replyWords {
		if fillerWords[w] {
			continue
		}
		content++
		if in[w] {
			hit++
		}
	}
	return content >= 3 && float64(hit) >= 0.7*float64(content)
}

// TaskReplyCompletes reports whether an owner reply answers a task step: it
// picks one of the step's options, or it is a short explicit done phrase.
// Questions and negations never count as a done phrase.
func TaskReplyCompletes(text string, options []string) bool {
	if ReplyMatchesOption(text, options) {
		return true
	}
	text = stripSummonPrefix(text)
	norm := normalizeReply(text)
	if norm == "" || strings.Contains(text, "?") {
		return false
	}
	words := strings.Fields(norm)
	for _, neg := range []string{"not", "never", "no", "haven't", "havent", "hasn't", "hasnt", "isn't", "isnt", "didn't", "didnt", "don't", "dont", "can't", "cant", "won't", "wont", "yet"} {
		for _, w := range words {
			if w == neg {
				return false
			}
		}
	}
	if len(words) > maxCompletionWords {
		return false
	}
	padded := " " + norm + " "
	for _, p := range donePhrases {
		if strings.Contains(padded, " "+p+" ") {
			return true
		}
	}
	return false
}

// normalizeReply lower-cases, turns punctuation into spaces (keeping the
// apostrophes inside contractions) and collapses runs of space.
func normalizeReply(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '\u2019':
			if r == '\u2019' {
				r = '\''
			}
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
