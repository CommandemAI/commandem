package chatarchive

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const identityProbeBytes = 64 << 10
const identityProbeRecords = 64

// This bounded provider-recorded observation is neither vendor-signed identity
// nor a whole-file audit. Never resolve a path from record-supplied cwd text.
func proveClaudeIdentity(source *sourceFile, budget *readBudget, scope Scope) (*witness, error) {
	n := int64(identityProbeBytes)
	if source.initial.Size() < n {
		n = source.initial.Size()
	}
	if n == 0 {
		return nil, fail("source_identity_unavailable")
	}
	raw := make([]byte, n)
	if err := budget.readAt(raw, 0); err != nil {
		return nil, err
	}
	position := 0
	for records := 0; records < identityProbeRecords && position < len(raw); records++ {
		end := bytes.IndexByte(raw[position:], '\n')
		if end < 0 {
			break
		}
		end += position + 1
		line := raw[position:end]
		position = end
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if !utf8.Valid(line) {
			return nil, fail("malformed_record")
		}
		if err := uniqueJSONKeys(line); err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(line, &fields) != nil || fields == nil {
			return nil, fail("malformed_record")
		}
		for key := range fields {
			for _, known := range []string{"type", "cwd", "sessionId"} {
				if key != known && strings.EqualFold(key, known) {
					return nil, fail("conflicting_schema")
				}
			}
		}
		var envelope claudeEnvelope
		if json.Unmarshal(line, &envelope) != nil {
			return nil, fail("malformed_record")
		}
		_, hasCWD := fields["cwd"]
		_, hasSession := fields["sessionId"]
		// Any explicit ownership field must agree, including non-proof metadata.
		if hasCWD && envelope.CWD != scope.WorkingDir || hasSession && envelope.SessionID != scope.SessionID {
			return nil, fail("source_scope_mismatch")
		}
		if envelope.Type != "user" && envelope.Type != "assistant" {
			switch envelope.Type {
			case "progress", "file-history-snapshot", "summary", "system", "queue-operation", "last-prompt", "result", "session_meta":
				continue
			default:
				return nil, fail("unsupported_record")
			}
		}
		// Only a single complete conversation envelope establishes proof.
		// Matching partial fields on recognized ignored metadata did not.
		if hasCWD != hasSession {
			return nil, fail("source_identity_unavailable")
		}
		if !hasCWD {
			continue
		}
		if _, err := decodeClaude(line, scope, budget.limits); err != nil {
			return nil, err
		}
		if err := source.recheck(); err != nil {
			return nil, err
		}
		return &witness{Kind: "header", Start: 0, End: int64(end), Digest: hashBytes(raw[:end])}, nil
	}
	return nil, fail("source_identity_unavailable")
}
