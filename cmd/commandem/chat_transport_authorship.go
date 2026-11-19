package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/CommandemAI/commandem/internal/privacygate"
)

// nonStdioAuthorship filters the chat input of a session whose client is NOT
// on the proxy's own local stdio: the unix-v1 shared-session transport, where
// any attached client's lines arrive over a socket.
//
// Privacy guardrail redesign, section 4 (Authorship): an owner claim is
// established only by "local stdio chat from the app or TTY", and "Go
// downgrades to unknown when ... the transport is not local stdio". So here:
//
//   - every authorship declaration is rewritten to unknown before the chat
//     proxy reads it. The proxy decodes a turn with encoding/json, which
//     matches a key case-insensitively and lets the last duplicate win, so
//     every spelling it would accept is removed, not only the exact key;
//
//   - an acknowledgement line (type privacy_ack) is dropped. It is the
//     owner's answer in the app; an attached client must not be able to
//     acknowledge text it sent itself. The gate refuses it as well
//     (privacygate.Acknowledge needs the owner's stdio seam); dropping it here
//     keeps the line from ever reaching the proxy.
//
//   - an approval decision line (any member whose key folds to confirm_id,
//     which is how the proxy recognizes an Allow, a Deny, a scoped grant or
//     an MCP form answer) is dropped and the refusal is logged. Ruling
//     (m-5bbca894): a decision is accepted only on the proxy's own stdin; an
//     attached client, the first one, a successor after owner death or even
//     the live owner, has no proof of being the person at the card. The
//     card stays pending and fails closed on its own timeout.
//
// Nothing else is changed: text, images, ids and other control lines pass
// through, and a line with no declaration is forwarded byte for byte.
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
				if out, keep := filterNonStdioLine(line); keep {
					if newline {
						out = append(out, '\n')
					}
					if _, werr := writer.Write(out); werr != nil {
						return
					}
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

// filterNonStdioLine is the per-line filter. keep=false drops the line.
func filterNonStdioLine(line []byte) (out []byte, keep bool) {
	if isAcknowledgementLine(line) {
		return nil, false
	}
	if isDecisionLine(line) {
		fmt.Fprintln(os.Stderr, "commandem: chat transport refused an approval decision forwarded over the attach path; decisions are accepted only on the proxy's own stdin (the card stays pending)")
		return nil, false
	}
	return downgradeAuthorshipLine(line), true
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

// isAcknowledgementLine reports a line the proxy could read as a privacy_ack:
// any member whose key folds to "type" with that value. Strictest wins: one
// such member is enough, whatever its duplicates say.
func isAcknowledgementLine(line []byte) bool {
	keys, values, ok := rawObject(line)
	if !ok {
		return false
	}
	for i, key := range keys {
		var kind string
		if strings.EqualFold(key, "type") && json.Unmarshal(values[i], &kind) == nil && kind == "privacy_ack" {
			return true
		}
	}
	return false
}

// isDecisionLine reports a line the proxy could read as an approval decision:
// any member whose key folds to "confirm_id" (the proxy decodes with
// encoding/json, which matches case-insensitively). Strictest wins. A line
// that is not one JSON object is not a decision to the proxy either (its
// decoder fails), so it is left to the normal path.
func isDecisionLine(line []byte) bool {
	keys, _, ok := rawObject(line)
	if !ok {
		return false
	}
	for _, key := range keys {
		if strings.EqualFold(key, "confirm_id") {
			return true
		}
	}
	return false
}

// downgradeAuthorshipLine rewrites a declared authorship to unknown: every
// member whose key folds to "authorship" (strings.EqualFold is the same
// Unicode simple folding encoding/json uses) is removed and one exact
// "authorship":"unknown" is written. A line that is not a JSON object, or
// declares nothing, is returned unchanged.
func downgradeAuthorshipLine(line []byte) []byte {
	keys, values, ok := rawObject(line)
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
	// Keep every other member in its original order, including duplicate and
	// case-variant keys. A map would reorder them and change the proxy's
	// case-insensitive, last-matching-member decoder semantics.
	out := make([]byte, 0, len(line)+24)
	out = append(out, '{')
	for i, key := range keys {
		if strings.EqualFold(key, "authorship") {
			continue
		}
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return line
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(out, encodedKey...)
		out = append(out, ':')
		out = append(out, values[i]...)
	}
	if len(out) > 1 {
		out = append(out, ',')
	}
	return append(out, `"authorship":"unknown"}`...)
}

// declareChatInputSeam tells the privacy gate where this chat's input comes
// from. Only the process's own stdio is the owner's seam (a pipe from the app,
// or a terminal); the unix-v1 host reads attached clients from a socket and
// stays SeamOther, so nothing it receives can acknowledge a refusal.
func declareChatInputSeam(mode string, terminal bool) {
	switch {
	case mode != "stdio":
		privacygate.SetInputSeam(privacygate.SeamOther)
	case terminal:
		privacygate.SetInputSeam(privacygate.SeamTerminal)
	default:
		privacygate.SetInputSeam(privacygate.SeamStdio)
	}
}

func chatStdinIsTerminal() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
