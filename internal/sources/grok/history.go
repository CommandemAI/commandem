// Package grok reads the saved conversations Grok Build keeps on disk. It is
// read-only: it never writes Grok's files and never opens its SQLite index.
// A session lives at <root>/sessions/<percent-encoded cwd>/<id>/ with a
// summary.json (format gate), chat_history.jsonl (the transcript) and
// rewind_points.jsonl (the time of each prompt). See
// the acp history readers design note (internal).
package grok

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	transcriptBytes = 16 * 1024 * 1024
	lineBytes       = 4 * 1024 * 1024
	supportedFormat = 1
)

// ErrUnsupported means the session exists but its summary.json is missing or
// declares a chat_format_version this reader does not know.
var ErrUnsupported = errors.New("grok: unsupported saved session format")

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// HistoryMessage is one visible turn. Timestamp is approximate for assistant
// turns: Grok records no per-message time.
type HistoryMessage struct {
	Role, Text, Timestamp string
}

// History is the visible conversation.
type History struct {
	Messages  []HistoryMessage
	Truncated bool
}

type summary struct {
	CreatedAt         string `json:"created_at"`
	ChatFormatVersion *int   `json:"chat_format_version"`
}

type record struct {
	Type            string          `json:"type"`
	Content         json.RawMessage `json:"content"`
	PromptIndex     *int            `json:"prompt_index"`
	SyntheticReason json.RawMessage `json:"synthetic_reason"`
}

func root(agentHome string) (string, bool) {
	if agentHome != "" {
		return agentHome, true
	}
	if h := os.Getenv("GROK_HOME"); h != "" {
		return h, true
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(h, ".grok"), true
}

// encodeCWD percent-encodes everything but RFC 3986 unreserved characters, so
// "/" becomes "%2F".
func encodeCWD(cwd string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(cwd); i++ {
		c := cwd[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// sessionDir finds the id's folder: the encoded working directory first, then
// every other working-directory folder (a session can be resumed elsewhere).
func sessionDir(rootDir, workingDir, id string) string {
	sessions := filepath.Join(rootDir, "sessions")
	enc := ""
	if workingDir != "" {
		enc = encodeCWD(filepath.Clean(workingDir))
		if d := filepath.Join(sessions, enc, id); isDir(d) {
			return d
		}
	}
	entries, err := os.ReadDir(sessions)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.Name() == enc || !e.IsDir() {
			continue
		}
		if d := filepath.Join(sessions, e.Name(), id); isDir(d) {
			return d
		}
	}
	return ""
}

// ReadHistoryAt reads session `id`. os.ErrNotExist means no such session (or an
// id that is not a plain identifier); ErrUnsupported means an unknown format.
func ReadHistoryAt(agentHome, workingDir, id string) (History, error) {
	if !idPattern.MatchString(id) {
		return History{}, os.ErrNotExist
	}
	r, ok := root(agentHome)
	if !ok {
		return History{}, os.ErrNotExist
	}
	dir := sessionDir(r, workingDir, id)
	if dir == "" {
		return History{}, os.ErrNotExist
	}
	var sum summary
	raw, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil || json.Unmarshal(raw, &sum) != nil ||
		sum.ChatFormatVersion == nil || *sum.ChatFormatVersion != supportedFormat {
		return History{}, ErrUnsupported
	}
	times := promptTimes(filepath.Join(dir, "rewind_points.jsonl"))

	f, err := os.Open(filepath.Join(dir, "chat_history.jsonl"))
	if err != nil {
		return History{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return History{}, err
	}
	var h History
	if info.Size() > transcriptBytes {
		if _, err := f.Seek(info.Size()-transcriptBytes, io.SeekStart); err != nil {
			return History{}, err
		}
		h.Truncated = true
	}
	br := bufio.NewReaderSize(f, 1<<20)
	if h.Truncated {
		// The first line after the cut may be partial.
		if _, _, err := readLine(br); err != nil {
			return h, nil
		}
	}
	cur := sum.CreatedAt
	for {
		line, complete, err := readLine(br)
		if len(bytes.TrimSpace(line)) > 0 && line != nil {
			var rec record
			if json.Unmarshal(line, &rec) == nil {
				apply(&h, rec, times, &cur)
			}
		}
		_ = complete // a half-written last line fails to parse and is ignored
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return h, err
		}
	}
	return h, nil
}

// readLine returns one line without its newline. A line over lineBytes yields
// nil (skipped) after the rest of it is discarded. complete is false when the
// data ended without a newline.
func readLine(br *bufio.Reader) (line []byte, complete bool, err error) {
	var buf []byte
	over := false
	for {
		chunk, isPrefix, e := br.ReadLine()
		if !over {
			if len(buf)+len(chunk) > lineBytes {
				over, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if e != nil {
			if over {
				return nil, false, e
			}
			return buf, false, e
		}
		if !isPrefix {
			break
		}
	}
	if over {
		return nil, true, nil
	}
	return buf, true, nil
}

func promptTimes(path string) map[int]string {
	out := map[int]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64*1024)
	for {
		line, _, err := readLine(br)
		var p struct {
			PromptIndex *int   `json:"prompt_index"`
			CreatedAt   string `json:"created_at"`
		}
		if line != nil && json.Unmarshal(line, &p) == nil && p.PromptIndex != nil && p.CreatedAt != "" {
			if _, dup := out[*p.PromptIndex]; !dup {
				out[*p.PromptIndex] = p.CreatedAt
			}
		}
		if err != nil {
			return out
		}
	}
}

func apply(h *History, rec record, times map[int]string, cur *string) {
	switch rec.Type {
	case "user":
		if rec.PromptIndex == nil || hasValue(rec.SyntheticReason) {
			return
		}
		text := userText(rec.Content)
		if text == "" {
			return
		}
		if t, ok := times[*rec.PromptIndex]; ok {
			*cur = t
		}
		h.Messages = append(h.Messages, HistoryMessage{Role: "user", Text: text, Timestamp: *cur})
	case "assistant":
		var s string
		if json.Unmarshal(rec.Content, &s) != nil {
			return
		}
		if s = strings.TrimSpace(s); s != "" {
			h.Messages = append(h.Messages, HistoryMessage{Role: "assistant", Text: s, Timestamp: *cur})
		}
	}
}

func hasValue(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && string(t) != "null" && string(t) != `""`
}

// userText joins the text blocks and unwraps Grok's <user_query> element.
// Injected blocks (<user_info>, <system-reminder>) yield "".
func userText(raw json.RawMessage) string {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		t := strings.TrimSpace(b.Text)
		if strings.HasPrefix(t, "<user_info>") || strings.HasPrefix(t, "<system-reminder>") {
			continue
		}
		const open, closing = "<user_query>", "</user_query>"
		if i := strings.Index(t, open); i >= 0 {
			rest := t[i+len(open):]
			if j := strings.Index(rest, closing); j >= 0 {
				rest = rest[:j]
			}
			t = strings.TrimSpace(rest)
		}
		if t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}
