package main

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/CommandemAI/commandem/internal/safeerr"
)

// webChatErrorSanitizer sits between the agent's NDJSON event stream and the
// phone. An error event's message is the agent's own text (a stderr line, a
// provider error): it can name file paths, tokens or raw Go errors, so it is
// passed only when safeerr.Clean finds it clean, else replaced by the fixed web
// copy. Every other event, and every other field, passes through byte for byte.
type webChatErrorSanitizer struct {
	w   io.Writer
	buf []byte
}

func (s *webChatErrorSanitizer) Write(p []byte) (int, error) {
	s.buf = append(s.buf, p...)
	for {
		i := bytes.IndexByte(s.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := s.buf[:i+1]
		out := sanitizeChatErrorLine(line)
		if _, err := s.w.Write(out); err != nil {
			s.buf = nil
			return len(p), err
		}
		s.buf = s.buf[i+1:]
	}
}

func sanitizeChatErrorLine(line []byte) []byte {
	if !bytes.Contains(line, []byte(`"error"`)) && !bytes.Contains(line, []byte(`"sidecar_error"`)) {
		return line
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(bytes.TrimRight(line, "\r\n"), &fields) != nil {
		return line
	}
	var event string
	if json.Unmarshal(fields["event"], &event) != nil || (event != "error" && event != "sidecar_error") {
		return line
	}
	changed := false
	_, safe := webReadFailureCopy(500)
	for _, key := range []string{"message", "text"} {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		var msg string
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		if cleaned := safeerr.Clean(msg, safe); cleaned != msg {
			b, _ := json.Marshal(cleaned)
			fields[key] = b
			changed = true
		}
	}
	if !changed {
		return line
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return line
	}
	return append(b, '\n')
}
