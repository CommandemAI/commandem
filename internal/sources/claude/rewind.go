package claude

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RewindSession creates a NEW claude session that is `sessionID` truncated to
// just before its `userIndex`-th user message (1-based). A caller resumes
// from the returned new session id and re-sends an edited message -- the
// "edit message N and rewind" operation. The ORIGINAL session file is never
// modified, so a bad rewind is non-destructive (delete the new file).
//
// FRAGILITY (deliberate, accepted): this manipulates claude's UNDOCUMENTED
// session .jsonl format -- a uuid/parentUuid tree of typed records, each
// carrying a per-line sessionId. We keep the kept lines BYTE-FOR-BYTE except
// the sessionId value (rewritten to the new id), so the uuid/parent chain in
// the retained prefix stays intact. Guarded: an unreadable file / a missing
// target message / a kept line whose sessionId can't be rewritten aborts
// with an error rather than writing a malformed session. Re-verify on a
// claude upgrade (cf. the contract-resilience doctrine).
//
// "User message" means a PROMPT: a user record whose text is non-empty -- the
// same records the chat replay shows as user bubbles. A tool_result record is
// also `"type":"user"` on disk; counting those (the original behavior) put the
// cut hundreds of records too early in any session that used tools.
func RewindSession(workingDir, sessionID string, userIndex int) (string, error) {
	return rewindSession(workingDir, sessionID, userIndex, false, "")
}

// RewindSessionFromEnd is the form the chat pane uses: fromEnd counts prompts
// backward from the END of the session (1 = the last prompt). The pane only
// holds a replayed TAIL of a long session (replayHistory keeps the last 150
// records, and compaction or the display clamp can shorten it further), so an
// index counted from the start of what the pane holds is not a position in
// the file. Counting from the end is stable under that truncation.
//
// expect, when non-empty, must appear in the target prompt's text (whitespace
// normalized, compared on its first 80 characters). A mismatch aborts rather
// than branching at the wrong place: owner report 2026-09-24, where a
// start-relative index 5 from a 5-bubble tail cut a 447-record session to its
// first two prompts and the resumed chat looked like it lost everything.
func RewindSessionFromEnd(workingDir, sessionID string, fromEnd int, expect string) (string, error) {
	return rewindSession(workingDir, sessionID, fromEnd, true, expect)
}

func rewindSession(workingDir, sessionID string, userIndex int, fromEnd bool, expect string) (string, error) {
	if userIndex < 1 {
		return "", fmt.Errorf("userIndex must be >= 1, got %d", userIndex)
	}
	dir, ok := sessionDir(workingDir)
	if !ok {
		return "", errors.New("could not resolve the claude projects dir")
	}
	src := filepath.Join(dir, sessionID+".jsonl")
	data, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("read session %s: %w", sessionID, err)
	}

	lines := bytes.Split(data, []byte("\n"))
	// Positions (line index) and text of every prompt, in file order.
	var at []int
	var texts []string
	for i, ln := range lines {
		if txt, ok := promptText(bytes.TrimSpace(ln)); ok {
			at = append(at, i)
			texts = append(texts, txt)
		}
	}
	if len(at) < userIndex {
		return "", fmt.Errorf("session %s has fewer than %d user messages", sessionID, userIndex)
	}
	k := userIndex - 1
	if fromEnd {
		k = len(at) - userIndex
	}
	cut := at[k]
	if expect != "" && !promptMatches(texts[k], expect) {
		return "", fmt.Errorf("user message %d of session %s does not match the message being edited; aborting rewind rather than branching at the wrong place", userIndex, sessionID)
	}

	newID, err := newSessionUUID()
	if err != nil {
		return "", err
	}
	oldKey := []byte(`"sessionId":"` + sessionID + `"`)
	newKey := []byte(`"sessionId":"` + newID + `"`)

	var out bytes.Buffer
	for _, ln := range lines[:cut] {
		ln = bytes.TrimSpace(ln)
		if len(ln) == 0 {
			continue
		}
		// Rewrite the sessionId in place (byte-exact otherwise) so claude
		// sees a session whose internal id matches the new filename. If a
		// kept line carries a sessionId we can't find in the compact form,
		// it likely uses a shape we don't understand -- abort rather than
		// resume a session with mixed ids.
		if bytes.Contains(ln, []byte(`"sessionId":`)) && !bytes.Contains(ln, oldKey) {
			return "", fmt.Errorf("unexpected sessionId shape in session %s; aborting rewind", sessionID)
		}
		out.Write(bytes.ReplaceAll(ln, oldKey, newKey))
		out.WriteByte('\n')
	}

	dst := filepath.Join(dir, newID+".jsonl")
	if err := os.WriteFile(dst, out.Bytes(), 0o644); err != nil {
		return "", fmt.Errorf("write rewound session: %w", err)
	}
	return newID, nil
}

// promptText reports whether a transcript line is a user PROMPT and returns
// its text. Mirrors agents.mapClaudeEvent: a user record's string content or
// its text blocks, trimmed; a record with no text (a tool_result) is not one.
func promptText(ln []byte) (string, bool) {
	if len(ln) == 0 {
		return "", false
	}
	var rec struct {
		Type    string `json:"type"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(ln, &rec) != nil || rec.Type != "user" {
		return "", false
	}
	if rec.Message.Role != "" && rec.Message.Role != "user" {
		return "", false
	}
	var b strings.Builder
	var str string
	if json.Unmarshal(rec.Message.Content, &str) == nil {
		b.WriteString(str)
	} else {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(rec.Message.Content, &blocks)
		for _, c := range blocks {
			if c.Type == "text" {
				b.WriteString(c.Text)
			}
		}
	}
	txt := strings.TrimSpace(b.String())
	return txt, txt != ""
}

// promptMatches is deliberately lenient about wrappers (the pane may send
// the edited text with a roadmap reference or attachment preamble around
// it) and strict about identity: the first 80 normalized characters of the
// expected text must occur in the prompt.
func promptMatches(prompt, expect string) bool {
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	e := []rune(norm(expect))
	if len(e) > 80 {
		e = e[:80]
	}
	return strings.Contains(norm(prompt), string(e))
}

// newSessionUUID returns a random RFC-4122 v4 UUID (claude session ids are
// UUIDs). Stdlib crypto/rand; no uuid dependency.
func newSessionUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
