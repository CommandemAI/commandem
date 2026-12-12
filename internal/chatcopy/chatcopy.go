// Package chatcopy keeps a small Commandem-owned copy of chat history for the
// agents whose own session files Commandem cannot (or does not yet) read. It is
// the fallback behind the local history readers: the chat engine writes the
// owner's sent text and the agent's final reply per turn, and reads the copy
// back before "ready" only when an agent has no reader or its reader gave the
// "unreadable format" notice. See the chat fallback copy design note (internal).
//
// Layout and format (state file, schema 1, additive):
//
//	<support>/chat_copy/<agent-dir>/<session-id>.jsonl      (folders 0700, files 0600)
//
// <agent-dir> is the agent name with ":" replaced by "-", so "acp:copilot" is
// stored in "acp-copilot". To keep that mapping one-to-one, a plain agent name
// that starts with "acp-" or "api-" is refused. Line 1 is a header
// {"schema":1,"agent":...,"session":...}; every other line is one message
// {"role":"user"|"assistant","text":...,"ts":RFC3339}. Unknown extra fields and
// unknown roles are ignored on read. Tool output, reasoning and attachments are
// never saved.
//
// Failure rules follow the state-file rules: a file that does not parse is
// renamed to <name>.corrupt and read as empty (never rewritten in place); a file
// whose header schema is newer than this build knows reads as empty and is never
// written, so it stays byte-identical.
package chatcopy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
)

const (
	// SchemaVersion is the newest schema this build reads and writes.
	SchemaVersion = 1
	// MaxMessages and MaxBytes bound one session's copy; the oldest messages are
	// dropped first.
	MaxMessages = 500
	MaxBytes    = 2 << 20
	// MaxTextBytes bounds one saved message; longer text is cut with
	// TruncationMarker appended.
	MaxTextBytes     = 64 << 10
	TruncationMarker = "\n[Commandem copy: message shortened]"
)

// ErrInvalid reports an agent name or session id that is not filesystem-safe.
var ErrInvalid = errors.New("chatcopy: invalid agent or session id")

// ErrNewerSchema reports a file written by a newer Commandem; it is left alone.
var ErrNewerSchema = errors.New("chatcopy: copy was written by a newer Commandem; left unchanged")

// skipAgents are the agents that never get a copy: Claude, Codex, Gemini and
// Antigravity have mature local readers, and the local model keeps its own
// record (localchat). To widen the copy to one of them later, delete its entry
// here; this is the only place the list lives. Grok, Copilot and every other
// agent (acp:*, Muse, goose, anything new) are eligible by default, because a
// vendor format change is exactly when a reader gives up.
var skipAgents = map[string]bool{
	"claude": true, "codex": true, "gemini": true, "antigravity": true, "local": true,
}

// Eligible reports whether a copy is kept for agentName (the value of the chat
// agent's Name()).
func Eligible(agentName string) bool {
	n := strings.ToLower(strings.TrimSpace(agentName))
	return n != "" && !skipAgents[n]
}

// Entry is one message to save.
type Entry struct {
	Role string // "user" or "assistant"
	Text string
	Ts   string // RFC3339; empty means now
}

// Message is one saved message, shaped like the local readers' messages.
type Message struct {
	Role, Text, Timestamp string
}

// History is a saved conversation, oldest first.
type History struct {
	Messages []Message
}

var (
	agentRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}(:[a-z0-9][a-z0-9._-]{0,63})?$`)
	sessionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

func agentDir(agent string) (string, bool) {
	if !agentRe.MatchString(agent) {
		return "", false
	}
	if !strings.Contains(agent, ":") && (strings.HasPrefix(agent, "acp-") || strings.HasPrefix(agent, "api-")) {
		return "", false
	}
	return strings.ReplaceAll(agent, ":", "-"), true
}

// SessionPath returns the copy's file path, or ErrInvalid.
func SessionPath(support, agent, session string) (string, error) {
	dir, ok := agentDir(agent)
	if !ok || !sessionRe.MatchString(session) || support == "" {
		return "", ErrInvalid
	}
	return filepath.Join(support, "chat_copy", dir, session+".jsonl"), nil
}

type header struct {
	Schema  int    `json:"schema"`
	Agent   string `json:"agent"`
	Session string `json:"session"`
}

type record struct {
	Role string `json:"role"`
	Text string `json:"text"`
	Ts   string `json:"ts,omitempty"`
}

type loadState int

const (
	stateMissing loadState = iota
	stateOK
	stateNewer
	stateCorrupt // already quarantined
)

// load parses the file. Unparsable files are quarantined here, so every caller
// treats corrupt as empty.
func load(path, agent, session string) ([]record, loadState) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, stateMissing
	}
	if !fi.Mode().IsRegular() || fi.Size() > 2*MaxBytes {
		_, _ = store.QuarantineCorrupt(path)
		return nil, stateCorrupt
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, stateMissing
	}
	lines := store.SplitLines(data)
	if len(lines) == 0 {
		return nil, stateMissing
	}
	var h header
	if json.Unmarshal(lines[0], &h) != nil || h.Schema < 1 {
		_, _ = store.QuarantineCorrupt(path)
		return nil, stateCorrupt
	}
	if h.Schema > SchemaVersion {
		return nil, stateNewer
	}
	if h.Agent != agent || h.Session != session {
		_, _ = store.QuarantineCorrupt(path)
		return nil, stateCorrupt
	}
	recs := make([]record, 0, len(lines)-1)
	for _, l := range lines[1:] {
		var r record
		if json.Unmarshal(l, &r) != nil {
			_, _ = store.QuarantineCorrupt(path)
			return nil, stateCorrupt
		}
		if r.Role != "user" && r.Role != "assistant" {
			continue
		}
		recs = append(recs, r)
	}
	return recs, stateOK
}

// Read returns the saved conversation. A missing, corrupt (quarantined) or
// newer-schema file reads as empty with a nil error; only an invalid agent or
// session id is an error.
func Read(support, agent, session string) (History, error) {
	path, err := SessionPath(support, agent, session)
	if err != nil {
		return History{}, err
	}
	recs, st := load(path, agent, session)
	if st != stateOK {
		return History{}, nil
	}
	h := History{Messages: make([]Message, 0, len(recs))}
	for _, r := range recs {
		h.Messages = append(h.Messages, Message{Role: r.Role, Text: r.Text, Timestamp: r.Ts})
	}
	return h, nil
}

func capText(s string) string {
	if len(s) <= MaxTextBytes {
		return s
	}
	cut := MaxTextBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + TruncationMarker
}

func encode(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// Append saves entries (user and assistant text only; other roles and blank
// text are dropped) at the end of the session's copy, enforcing the caps by
// dropping the oldest messages.
func Append(support, agent, session string, entries ...Entry) error {
	path, err := SessionPath(support, agent, session)
	if err != nil {
		return err
	}
	var add []record
	for _, e := range entries {
		if (e.Role != "user" && e.Role != "assistant") || strings.TrimSpace(e.Text) == "" {
			continue
		}
		ts := e.Ts
		if ts == "" {
			ts = time.Now().UTC().Format(time.RFC3339)
		}
		add = append(add, record{Role: e.Role, Text: capText(e.Text), Ts: ts})
	}
	if len(add) == 0 {
		return nil
	}
	root := filepath.Join(support, "chat_copy")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("chatcopy: %w", err)
	}
	_ = os.Chmod(root, 0o700)
	_ = os.Chmod(filepath.Dir(path), 0o700)

	existing, st := load(path, agent, session)
	if st == stateNewer {
		return ErrNewerSchema
	}
	hdr := encode(header{Schema: SchemaVersion, Agent: agent, Session: session})
	if st != stateOK {
		existing = nil
	}
	all := append(existing, add...)
	lines := make([][]byte, len(all))
	size := len(hdr) + 1
	for i, r := range all {
		lines[i] = encode(r)
		size += len(lines[i]) + 1
	}
	drop := 0
	for (len(all)-drop > MaxMessages || size > MaxBytes) && drop < len(all)-1 {
		size -= len(lines[drop]) + 1
		drop++
	}
	if drop > 0 {
		out := append(append([]byte{}, hdr...), '\n')
		for _, l := range lines[drop:] {
			out = append(append(out, l...), '\n')
		}
		return store.WriteAtomic(path, out, 0o600)
	}
	var b bytes.Buffer
	if st != stateOK {
		b.Write(hdr)
		b.WriteByte('\n')
	}
	for i := len(existing); i < len(lines); i++ {
		b.Write(lines[i])
		b.WriteByte('\n')
	}
	return store.AppendLine(path, bytes.TrimSuffix(b.Bytes(), []byte("\n")), 0o600)
}

// Delete removes one session's copy (and any quarantined .corrupt sibling). It
// reports whether anything was removed.
func Delete(support, agent, session string) (bool, error) {
	path, err := SessionPath(support, agent, session)
	if err != nil {
		return false, err
	}
	removed := false
	for _, p := range []string{path, path + ".corrupt"} {
		switch err := os.Remove(p); {
		case err == nil:
			removed = true
		case os.IsNotExist(err):
		default:
			return removed, fmt.Errorf("chatcopy: %w", err)
		}
	}
	return removed, nil
}

// DeleteAgent removes every saved copy for one agent and returns how many
// sessions were removed. It refuses a folder that is a symlink.
func DeleteAgent(support, agent string) (int, error) {
	dir, ok := agentDir(agent)
	if !ok || support == "" {
		return 0, ErrInvalid
	}
	path := filepath.Join(support, "chat_copy", dir)
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("chatcopy: %w", err)
	}
	if !fi.IsDir() {
		return 0, fmt.Errorf("chatcopy: %s is not a plain folder; not removed", dir)
	}
	n := 0
	if entries, err := os.ReadDir(path); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".jsonl") {
				n++
			}
		}
	}
	if err := os.RemoveAll(path); err != nil {
		return 0, fmt.Errorf("chatcopy: %w", err)
	}
	return n, nil
}
