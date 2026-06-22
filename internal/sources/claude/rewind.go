package claude

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
func RewindSession(workingDir, sessionID string, userIndex int) (string, error) {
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
	// Find the file position of the userIndex-th user-turn record.
	seen, cut := 0, -1
	for i, ln := range lines {
		ln = bytes.TrimSpace(ln)
		if len(ln) == 0 {
			continue
		}
		var rec struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(ln, &rec) != nil {
			continue // tolerate a record shape we don't model
		}
		if rec.Type == "user" {
			seen++
			if seen == userIndex {
				cut = i
				break
			}
		}
	}
	if cut < 0 {
		return "", fmt.Errorf("session %s has fewer than %d user messages", sessionID, userIndex)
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
