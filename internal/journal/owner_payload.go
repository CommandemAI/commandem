package journal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// normalizeOwnerPayload admits only a bounded reason, never an arbitrary event
// body. It cannot infer the semantics of prose or guarantee PII detection.
func normalizeOwnerPayload(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) > 2<<10 || !utf8.Valid(raw) {
		return nil, fmt.Errorf("%w: owner payload exceeds its private reason format", ErrInvalidEvent)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: owner payload must be an object", ErrInvalidEvent)
	}
	seen := false
	reason := ""
	for dec.More() {
		key, err := dec.Token()
		if err != nil || key != "reason" || seen {
			return nil, fmt.Errorf("%w: owner payload admits one reason field only", ErrInvalidEvent)
		}
		seen = true
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil || len(value) == 0 || value[0] != '"' || json.Unmarshal(value, &reason) != nil {
			return nil, fmt.Errorf("%w: owner reason must be text", ErrInvalidEvent)
		}
	}
	if _, err = dec.Token(); err != nil {
		return nil, fmt.Errorf("%w: owner payload is incomplete", ErrInvalidEvent)
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("%w: owner payload has trailing data", ErrInvalidEvent)
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, fmt.Errorf("%w: owner reason exceeds200characters", ErrInvalidEvent)
	}
	for _, r := range reason {
		if unicode.IsControl(r) {
			return nil, fmt.Errorf("%w: owner reason must be one plain line", ErrInvalidEvent)
		}
	}
	reason, _ = secrets.Redact(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, fmt.Errorf("%w: redacted owner reason exceeds200characters", ErrInvalidEvent)
	}
	if !seen {
		return json.RawMessage(`{}`), nil
	}
	b, err := json.Marshal(struct {
		Reason string `json:"reason"`
	}{reason})
	return b, err
}
