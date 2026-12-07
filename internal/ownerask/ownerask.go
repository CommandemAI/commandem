// Package ownerask resolves, at the moment an owner step is raised, which chat
// message asked it, and keeps a redacted excerpt of that message with the step.
//
// Trigger (owner 2026-11-25): a step stored the literal anchor (owner request) and the
// app resolved it at click time, so Go to chat landed hours of messages away
// from the asking message, and nothing was kept if the chat compacted or closed.
//
// Mechanism: the chat address (agent@lane) maps to a Claude session id through
// the chat lane ledger; the session transcript names each message by uuid. This
// package reads a bounded tail of that transcript once, picks the last assistant
// message with text, and returns its uuid (as "uuid:<id>") plus a redacted,
// capped tail excerpt. Deterministic and read-only; nothing here feeds policy.
package ownerask

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// MaxExcerptBytes caps the saved excerpt.
	MaxExcerptBytes = 2048
	// tailBytes bounds the transcript read: one tail window, never the file.
	tailBytes = 8 << 20
	// AnchorPrefix marks an anchor that names a transcript message uuid.
	AnchorPrefix = "uuid:"
)

// Why codes for Result.Note (an unresolved anchor or a withheld excerpt).
const (
	NoteNoChat         = "no_chat"
	NoteSessionUnknown = "session_unknown"
	NoteUnsupported    = "unsupported_agent"
	NoteNoTranscript   = "transcript_missing"
	NoteNoAssistant    = "no_assistant_message"
	NotePrivacy        = "excerpt_withheld_privacy"
)

// Result is what to store on the task. Anchor is empty when unresolved.
// The caller records Note and does not substitute the word latest.
type Result struct {
	Anchor    string
	Excerpt   string
	ExcerptAt string
	Note      string
}

// Options carries the ask-time context. PrivacyMode is COMMANDEM_PRIVACY_MODE of
// the asking process: an excerpt is kept only when it is explicitly "standard".
type Options struct {
	ChatRef     string // agent@lane address, or a bare Claude session id
	WorkingDir  string // the project's working directory
	Project     string
	PrivacyMode string
	Now         time.Time
}

// Resolve never fails: every failure is a Result with a Note.
func Resolve(o Options) Result {
	if strings.TrimSpace(o.ChatRef) == "" {
		return Result{Note: NoteNoChat}
	}
	agent, sid := lookup(o.ChatRef)
	if sid == "" {
		return Result{Note: NoteSessionUnknown}
	}
	if agent != "claude" {
		return Result{Note: NoteUnsupported}
	}
	path, ok := claude.SessionPath(o.WorkingDir, sid)
	if !ok {
		return Result{Note: NoteNoTranscript}
	}
	turns, err := claude.VisibleTranscriptTail(path, 0, tailBytes)
	if err != nil {
		return Result{Note: NoteNoTranscript}
	}
	var last *claude.Turn
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role == "assistant" && turns[i].UUID != "" && strings.TrimSpace(turns[i].Text) != "" {
			last = &turns[i]
			break
		}
	}
	if last == nil {
		return Result{Note: NoteNoAssistant}
	}
	res := Result{Anchor: AnchorPrefix + last.UUID}
	if o.PrivacyMode != "standard" {
		res.Note = NotePrivacy
		return res
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	res.Excerpt = Excerpt(last.Text)
	res.ExcerptAt = now.UTC().Format(time.RFC3339)
	return res
}

// ExcerptFor reads the message the sender named. It does not fall back to a
// later assistant message. Anchor in the result is empty; the caller keeps
// the uuid it was given. A missing message is NoteAnchorNotFound.
func ExcerptFor(o Options, uuid string) Result {
	uuid = strings.TrimSpace(uuid)
	uuid = strings.TrimPrefix(uuid, AnchorPrefix)
	if uuid == "" {
		return Result{Note: NoteNoAssistant}
	}
	if strings.TrimSpace(o.ChatRef) == "" {
		return Result{Note: NoteNoChat}
	}
	agent, sid := lookup(o.ChatRef)
	if sid == "" {
		return Result{Note: NoteSessionUnknown}
	}
	if agent != "claude" {
		return Result{Note: NoteUnsupported}
	}
	path, ok := claude.SessionPath(o.WorkingDir, sid)
	if !ok {
		return Result{Note: NoteNoTranscript}
	}
	turns, err := claude.VisibleTranscriptTail(path, 0, tailBytes)
	if err != nil {
		return Result{Note: NoteNoTranscript}
	}
	var hit *claude.Turn
	for i := range turns {
		if turns[i].UUID == uuid && strings.TrimSpace(turns[i].Text) != "" {
			hit = &turns[i]
			break
		}
	}
	if hit == nil {
		return Result{Note: NoteAnchorNotFound}
	}
	if o.PrivacyMode != "standard" {
		return Result{Note: NotePrivacy}
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	return Result{Excerpt: Excerpt(hit.Text), ExcerptAt: now.UTC().Format(time.RFC3339)}
}

// Excerpt redacts first, then keeps the last MaxExcerptBytes (the question sits
// at the end of the message), so a secret cut by the cap is never half shown.
func Excerpt(text string) string {
	red, _ := secrets.Redact(strings.TrimSpace(text))
	if len(red) <= MaxExcerptBytes {
		return red
	}
	cut := red[len(red)-MaxExcerptBytes:]
	for len(cut) > 0 && !utf8.RuneStart(cut[0]) {
		cut = cut[1:]
	}
	return "..." + cut
}

// lookup maps a chat address to (agent, session id) through the lane ledger. A
// bare id with no ledger row is read as a Claude session id.
func lookup(ref string) (string, string) {
	ref = strings.TrimSpace(ref)
	if snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json")); err == nil {
		want := strings.ToLower(ref)
		for _, l := range snap.Lanes {
			if l.Address == nil || strings.ToLower(*l.Address) != want {
				continue
			}
			agent, sid := "", ""
			if l.Agent != nil {
				agent = strings.ToLower(*l.Agent)
			}
			if l.SessionID != nil {
				sid = *l.SessionID
			}
			return agent, sid
		}
	}
	if !strings.Contains(ref, "@") && !strings.Contains(ref, ":") {
		return "claude", ref
	}
	return "", ""
}

// LookupSession maps a chat address to (agent, session id) through the lane
// ledger; a bare id is read as a Claude session id. Empty when unknown.
func LookupSession(ref string) (string, string) { return lookup(ref) }
