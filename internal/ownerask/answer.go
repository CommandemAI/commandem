package ownerask

// Answer detection for owner steps (owner decision 2026-11-25): a decision step
// closes on the owner's reply in the chat that asked, a task step is only
// marked answered. Everything here is deterministic and read-only on the
// transcript; the result lives in a support-dir sidecar (answers.go), never in
// the repo, so a daemon read cannot dirty a checkout.

import (
	"os"
	"strings"
	"time"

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
