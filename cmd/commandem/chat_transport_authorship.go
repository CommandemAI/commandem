package main

import (
	"bufio"
	"encoding/json"
	"io"
)

// nonStdioAuthorship filters the chat input of a session whose client is NOT
// on the proxy's own local stdio: the unix-v1 shared-session transport, where
// any attached client's lines arrive over a socket.
//
// Privacy guardrail redesign, section 4 (Authorship): an owner claim is
// established only by "local stdio chat from the app or TTY", and "Go
// downgrades to unknown when ... the transport is not local stdio". So every
// authorship declaration that arrives here is rewritten to unknown before the
// chat proxy reads it. Nothing else is changed: text, images, ids, control
// lines and an acknowledgement line pass through (an ack is bound to its exact
// text, authorship and occurrence at the gate, so it cannot be spent on
// anything else). A line with no declaration is forwarded byte for byte.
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

// downgradeAuthorshipLine rewrites a declared authorship to unknown. A line
// that is not a JSON object, or declares nothing, is returned unchanged.
func downgradeAuthorshipLine(line []byte) []byte {
	var object map[string]json.RawMessage
	if json.Unmarshal(line, &object) != nil {
		return line
	}
	if _, declared := object["authorship"]; !declared {
		return line
	}
	object["authorship"] = json.RawMessage(`"unknown"`)
	out, err := json.Marshal(object)
	if err != nil {
		return line
	}
	return out
}
