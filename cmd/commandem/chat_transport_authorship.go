package main

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// nonStdioAuthorship filters the chat input of a session whose client is NOT
// on the proxy's own local stdio: the unix-v1 shared-session transport, where
// any attached client's lines arrive over a socket.
//
// Privacy guardrail redesign, section 4 (Authorship): an owner claim is
// established only by "local stdio chat from the app or TTY", and "Go
// downgrades to unknown when ... the transport is not local stdio". So every
// authorship declaration that arrives here is rewritten to unknown before the
// chat proxy reads it. The proxy decodes a turn with encoding/json, which
// matches a key case-insensitively and lets the last duplicate win, so every
// spelling it would accept is removed, not only the exact key.
//
// Nothing else is changed: text, images, ids, control lines and an
// acknowledgement line pass through, and a line with no declaration is
// forwarded byte for byte.
// Close the returned reader when the session ends so the copier stops.
func nonStdioAuthorship(input io.Reader) io.ReadCloser {
	reader, writer := io.Pipe()
	go func() {
		buffered := bufio.NewReaderSize(input, 64*1024)
		for {
			// ReadBytes has no line-length ceiling; the transport already
			// bounds a command (Limits.CommandBytes).
			line, err := buffered.ReadBytes('\n')
			if len(line) > 0 {
				newline := line[len(line)-1] == '\n'
				if newline {
					line = line[:len(line)-1]
				}
				out := downgradeAuthorshipLine(line)
				if newline {
					out = append(out, '\n')
				}
				if _, werr := writer.Write(out); werr != nil {
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				writer.CloseWithError(err)
				return
			}
		}
	}()
	return reader
}

// rawObject decodes one JSON object keeping EVERY member in order, duplicates
// and case variants included. A map would silently keep one of each.
func rawObject(line []byte) (keys []string, values []json.RawMessage, ok bool) {
	dec := json.NewDecoder(strings.NewReader(string(line)))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, nil, false
	}
	for dec.More() {
		tok, err := dec.Token()
		key, isString := tok.(string)
		if err != nil || !isString {
			return nil, nil, false
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, nil, false
		}
		keys, values = append(keys, key), append(values, value)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, nil, false // trailing data: not one object
	}
	return keys, values, true
}

// downgradeAuthorshipLine rewrites a declared authorship to unknown: every
// member whose key folds to "authorship" (strings.EqualFold is the same
// Unicode simple folding encoding/json uses) is removed and one exact
// "authorship":"unknown" is written. A line that is not a JSON object, or
// declares nothing, is returned unchanged.
func downgradeAuthorshipLine(line []byte) []byte {
	keys, _, ok := rawObject(line)
	if !ok {
		return line
	}
	declared := false
	for _, key := range keys {
		declared = declared || strings.EqualFold(key, "authorship")
	}
	if !declared {
		return line
	}
	// The map keeps one value per exact key (the last, as the proxy would);
	// only the authorship members are dropped.
	var object map[string]json.RawMessage
	if json.Unmarshal(line, &object) != nil {
		return line
	}
	for key := range object {
		if strings.EqualFold(key, "authorship") {
			delete(object, key)
		}
	}
	object["authorship"] = json.RawMessage(`"unknown"`)
	out, err := json.Marshal(object)
	if err != nil {
		return line
	}
	return out
}
