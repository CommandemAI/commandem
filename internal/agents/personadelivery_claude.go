package agents

import "sync"

// claudePersonaTracker carries a persona swap for ONE Claude chat process.
//
// Trigger: claude ignores a changed --append-system-prompt on --resume (live
// check 2026-11-12, the data persona live checks note (internal)), so a persona swapped
// mid-chat must also reach the model as conversation text. The tracker holds
// that block until the next user turn takes it (once), and keeps the
// per-session record (personarecord.go) so a relaunch neither repeats the block
// nor forgets the session was swapped.
type claudePersonaTracker struct {
	mu      sync.Mutex
	persona *ChatPersona
	pending string // block not yet delivered
	swapped bool
	session string // provider session id once known (the resume id, or the new one)
	saved   bool   // the record for this process was written
}

// newClaudePersonaTracker builds the tracker from the delivery plan.
func newClaudePersonaTracker(plan PersonaDelivery, p *ChatPersona, resumeID string) *claudePersonaTracker {
	t := &claudePersonaTracker{persona: p, pending: plan.InstructionMessage, swapped: plan.Swapped}
	if resumeID != "" && resumeID != ResumeLatest {
		t.session = resumeID
	}
	return t
}

// take returns the swap block exactly once and records the delivery.
func (t *claudePersonaTracker) take() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	msg := t.pending
	t.pending = ""
	sid := t.session
	t.mu.Unlock()
	if msg == "" {
		return ""
	}
	if sid != "" {
		_ = savePersonaRecord("claude", sid, t.persona, true)
		t.mu.Lock()
		t.saved = true
		t.mu.Unlock()
	}
	return msg
}

// noteSession learns the provider session id. A new session records the persona
// it was created with (no block, no swap); a resumed one that already recorded
// its delivery is left alone.
func (t *claudePersonaTracker) noteSession(sid string) {
	if t == nil || sid == "" {
		return
	}
	t.mu.Lock()
	if t.session == "" {
		t.session = sid
	}
	record := !t.saved && t.pending == ""
	swapped := t.swapped
	if record {
		t.saved = true
	}
	use := t.session
	t.mu.Unlock()
	if record && t.persona != nil {
		_ = savePersonaRecord("claude", use, t.persona, swapped)
	}
}

// compose prepends a pending swap block to the user's turn text.
func (t *claudePersonaTracker) compose(text string) string {
	if msg := t.take(); msg != "" {
		return msg + "\n\n" + text
	}
	return text
}
