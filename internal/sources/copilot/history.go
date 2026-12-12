// Package copilot reads the saved conversations GitHub Copilot CLI keeps on
// disk. It is read-only: it never writes Copilot's files and never opens its
// SQLite store. A session lives at <root>/session-state/<id>/events.jsonl, one
// JSON envelope per line. See the acp history readers design note (internal).
package copilot

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	transcriptBytes = 16 * 1024 * 1024
	lineBytes       = 4 * 1024 * 1024
	// supportedVersion is the only data.version of session.start this reader
	// knows, compared as the raw JSON text. Real Copilot sessions write it as
	// the JSON NUMBER 1; the string "1", 1.0, 2, true and a missing field are all
	// something else and are refused.
	supportedVersion = "1"
)

// ErrUnsupported means the event log has no session.start event, or a
// session.start whose data.version is not the JSON number 1.
var ErrUnsupported = errors.New("copilot: unsupported saved session format")

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// HistoryMessage is one visible turn with the event's own RFC 3339 timestamp.
type HistoryMessage struct {
	Role, Text, Timestamp string
}

// History is the visible conversation.
type History struct {
	Messages  []HistoryMessage
	Truncated bool
}

type envelope struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Data      struct {
		Version json.RawMessage `json:"version"`
		Content json.RawMessage `json:"content"`
	} `json:"data"`
}

func root(home string) (string, bool) {
	if home != "" {
		return home, true
	}
	if h := os.Getenv("COPILOT_HOME"); h != "" {
		return h, true
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(h, ".copilot"), true
}

// ReadHistoryAt reads session `id`. os.ErrNotExist means no such session, no
// event log, or an id that is not a plain identifier. ErrUnsupported means an
// unknown format.
//
// A session folder that has a workspace.yaml but no events.jsonl is a session
// Copilot created and never ran a turn in: it reads as empty history with no
// error, not as a missing or unreadable session.
//
// Version rule: when the whole file fits the tail cap, a session.start with
// data.version the JSON number 1 must be present and none may say otherwise.
// When the cap cut the file, session.start may be out of view, so the tail is
// accepted unless a session.start inside it shows a different version.
func ReadHistoryAt(home, id string) (History, error) {
	if !idPattern.MatchString(id) {
		return History{}, os.ErrNotExist
	}
	r, ok := root(home)
	if !ok {
		return History{}, os.ErrNotExist
	}
	dir := filepath.Join(r, "session-state", id)
	f, err := os.Open(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if w, werr := os.Stat(filepath.Join(dir, "workspace.yaml")); werr == nil && w.Mode().IsRegular() {
				return History{}, nil
			}
		}
		return History{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return History{}, err
	}
	if !info.Mode().IsRegular() {
		return History{}, os.ErrNotExist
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
		if _, err := readLine(br); err != nil {
			return h, nil
		}
	}
	started := false
	for {
		line, err := readLine(br)
		if len(bytes.TrimSpace(line)) > 0 {
			var ev envelope
			// A malformed or half-written line fails to parse and is ignored.
			if json.Unmarshal(line, &ev) == nil {
				switch ev.Type {
				case "session.start":
					if string(bytes.TrimSpace(ev.Data.Version)) != supportedVersion {
						return History{}, ErrUnsupported
					}
					started = true
				case "user.message":
					appendText(&h, "user", ev)
				case "assistant.message":
					appendText(&h, "assistant", ev)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return h, err
		}
	}
	if !started && !h.Truncated {
		return History{}, ErrUnsupported
	}
	return h, nil
}

func appendText(h *History, role string, ev envelope) {
	var s string
	if json.Unmarshal(ev.Data.Content, &s) != nil {
		return
	}
	if s = strings.TrimSpace(s); s != "" {
		h.Messages = append(h.Messages, HistoryMessage{Role: role, Text: s, Timestamp: ev.Timestamp})
	}
}

// readLine returns one line without its newline. A line over lineBytes yields
// nil (skipped) after the rest of it is discarded. The error is io.EOF at the
// end of the data; a final line without a newline is returned with that error.
func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	over := false
	for {
		chunk, isPrefix, err := br.ReadLine()
		if !over {
			if len(buf)+len(chunk) > lineBytes {
				over, buf = true, nil
			} else {
				buf = append(buf, chunk...)
			}
		}
		if err != nil {
			if over {
				return nil, err
			}
			return buf, err
		}
		if !isPrefix {
			break
		}
	}
	if over {
		return nil, nil
	}
	return buf, nil
}
