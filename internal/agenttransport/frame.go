// Package agenttransport supplies bounded newline JSON-RPC mechanics for a
// caller-owned subprocess. It does not implement ACP methods, provider policy,
// executable discovery, credentials, capabilities or session state.
package agenttransport

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"unicode/utf8"
)

var (
	ErrFrame      = errors.New("invalid stdio JSON-RPC frame")
	ErrFrameLimit = errors.New("stdio JSON-RPC frame limit exceeded")
)

// Frame carries one envelope. Nil ID means notification; raw null is an
// explicit ID. Nil Result means absent; raw null is a successful null result.
// Payload semantics and method authorization are entirely caller-owned.
type Frame struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *RPCError
}

// RPCError is a peer error response, not a transport success or zero usage.
type RPCError struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("peer JSON-RPC error %d", e.Code)
}

// DecodeFrame checks one envelope without a delimiter. It rejects batches and
// fractional/exponent IDs as outside this subset. Unknown envelope extensions
// are tolerated but not interpreted; duplicate keys are always ambiguous.
func DecodeFrame(raw []byte, maxBytes int) (Frame, error) {
	if maxBytes <= 0 || maxBytes > hardFrameBytes {
		return Frame{}, fmt.Errorf("%w: invalid byte cap", ErrFrameLimit)
	}
	if len(raw) > maxBytes {
		return Frame{}, ErrFrameLimit
	}
	if !utf8.Valid(raw) || bytes.ContainsAny(raw, "\r\n") {
		return Frame{}, fmt.Errorf("%w: requires UTF-8 with no embedded newline", ErrFrame)
	}
	if !validEscapedUnicode(raw) {
		return Frame{}, fmt.Errorf("%w: requires paired Unicode surrogate escapes", ErrFrame)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return Frame{}, fmt.Errorf("%w: requires one object", ErrFrame)
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		tok, err = d.Token()
		if err != nil {
			return Frame{}, fmt.Errorf("%w: malformed envelope", ErrFrame)
		}
		key, ok := tok.(string)
		if !ok {
			return Frame{}, fmt.Errorf("%w: malformed key", ErrFrame)
		}
		if _, duplicate := fields[key]; duplicate {
			return Frame{}, fmt.Errorf("%w: duplicate envelope key", ErrFrame)
		}
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return Frame{}, fmt.Errorf("%w: malformed envelope value", ErrFrame)
		}
		fields[key] = value
	}
	if tok, err = d.Token(); err != nil || tok != json.Delim('}') {
		return Frame{}, fmt.Errorf("%w: unterminated object", ErrFrame)
	}
	if _, err = d.Token(); err != io.EOF {
		return Frame{}, fmt.Errorf("%w: trailing envelope data", ErrFrame)
	}
	var version string
	if json.Unmarshal(fields["jsonrpc"], &version) != nil || version != "2.0" {
		return Frame{}, fmt.Errorf("%w: JSON-RPC version must be 2.0", ErrFrame)
	}
	f := Frame{ID: fields["id"], Params: fields["params"], Result: fields["result"]}
	if f.ID != nil {
		if _, err = idKey(f.ID); err != nil {
			return Frame{}, err
		}
	}
	method, isMethod := fields["method"]
	peerError, isError := fields["error"]
	if isMethod {
		if json.Unmarshal(method, &f.Method) != nil || f.Method == "" {
			return Frame{}, fmt.Errorf("%w: method requires a nonempty string", ErrFrame)
		}
		if f.Result != nil || isError {
			return Frame{}, fmt.Errorf("%w: request contains response fields", ErrFrame)
		}
		if f.Params != nil && !structured(f.Params) {
			return Frame{}, fmt.Errorf("%w: params require an object or array", ErrFrame)
		}
	} else {
		if f.ID == nil || f.Params != nil || (f.Result != nil) == isError {
			return Frame{}, fmt.Errorf("%w: response requires ID and exactly one result or error", ErrFrame)
		}
		if isError {
			f.Error, err = decodeError(peerError)
			if err != nil {
				return Frame{}, err
			}
		}
	}
	return f, nil
}

// EncodeFrame validates and produces one newline-terminated envelope. Payload
// RawMessages are checked before encoding because encoding/json repairs invalid
// UTF-8 inside Go strings, which would hide a malformed caller payload.
func EncodeFrame(f Frame, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 || maxBytes > hardFrameBytes {
		return nil, ErrFrameLimit
	}
	inputBytes := len(f.ID) + len(f.Method) + len(f.Params) + len(f.Result)
	if f.Error != nil {
		inputBytes += len(f.Error.Message) + len(f.Error.Data)
	}
	if inputBytes > maxBytes {
		return nil, ErrFrameLimit
	}
	if !utf8.ValidString(f.Method) || (f.Error != nil && !utf8.ValidString(f.Error.Message)) {
		return nil, fmt.Errorf("%w: invalid UTF-8 field", ErrFrame)
	}
	for _, raw := range []json.RawMessage{f.ID, f.Params, f.Result} {
		if raw != nil && (!utf8.Valid(raw) || !json.Valid(raw)) {
			return nil, fmt.Errorf("%w: invalid raw JSON payload", ErrFrame)
		}
	}
	if f.Error != nil && f.Error.Data != nil && (!utf8.Valid(f.Error.Data) || !json.Valid(f.Error.Data)) {
		return nil, fmt.Errorf("%w: invalid raw error data", ErrFrame)
	}
	envelope := map[string]any{"jsonrpc": "2.0"}
	if f.ID != nil {
		envelope["id"] = f.ID
	}
	if f.Method != "" {
		envelope["method"] = f.Method
	}
	if f.Params != nil {
		envelope["params"] = f.Params
	}
	if f.Result != nil {
		envelope["result"] = f.Result
	}
	if f.Error != nil {
		envelope["error"] = f.Error
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("%w: encoding failed", ErrFrame)
	}
	if _, err = DecodeFrame(raw, maxBytes); err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func structured(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && (raw[0] == '{' || raw[0] == '[')
}

func decodeError(raw []byte) (*RPCError, error) {
	// Error members are structural too; duplicates cannot silently select an
	// alternate code/message. Its data remains opaque.
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%w: error requires object", ErrFrame)
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: malformed error", ErrFrame)
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("%w: malformed error key", ErrFrame)
		}
		if _, exists := fields[key]; exists {
			return nil, fmt.Errorf("%w: duplicate error key", ErrFrame)
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, fmt.Errorf("%w: malformed error value", ErrFrame)
		}
		fields[key] = value
	}
	if tok, err = d.Token(); err != nil || tok != json.Delim('}') {
		return nil, fmt.Errorf("%w: malformed error", ErrFrame)
	}
	e := &RPCError{Data: fields["data"]}
	if json.Unmarshal(fields["code"], &e.Code) != nil || bytes.Equal(fields["code"], []byte("null")) || json.Unmarshal(fields["message"], &e.Message) != nil || bytes.Equal(fields["message"], []byte("null")) {
		return nil, fmt.Errorf("%w: error requires integer code and string message", ErrFrame)
	}
	return e, nil
}

func idKey(raw []byte) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 256 {
		return "", fmt.Errorf("%w: ID limit/type", ErrFrame)
	}
	if bytes.Equal(raw, []byte("null")) {
		return "null", nil
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil && utf8.ValidString(s) {
			return "s:" + s, nil
		}
	} else {
		start := 0
		if raw[0] == '-' {
			start = 1
		}
		integer := start < len(raw)
		for _, ch := range raw[start:] {
			integer = integer && ch >= '0' && ch <= '9'
		}
		if integer {
			var n big.Int
			if _, ok := n.SetString(string(raw), 10); ok {
				return "n:" + n.String(), nil
			}
		}
	}
	return "", fmt.Errorf("%w: ID requires string, null or decimal integer", ErrFrame)
}

// encoding/json substitutes U+FFFD for lone surrogate escapes. Reject them
// before decoding string identities so two malformed IDs cannot collapse.
func validEscapedUnicode(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || raw[i] != '\\' {
			continue
		}
		if i+1 >= len(raw) {
			return false
		}
		if raw[i+1] != 'u' {
			i++
			continue
		}
		if i+5 >= len(raw) {
			return false
		}
		n, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
		if err != nil {
			return false
		}
		i += 5
		if n >= 0xdc00 && n <= 0xdfff {
			return false
		}
		if n >= 0xd800 && n <= 0xdbff {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			low, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if err != nil || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}

func readFrame(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var raw []byte
	for {
		part, err := r.ReadSlice('\n')
		terminated := len(part) > 0 && part[len(part)-1] == '\n'
		if terminated {
			part = part[:len(part)-1]
		}
		if len(raw)+len(part) > maxBytes {
			return nil, ErrFrameLimit
		}
		raw = append(raw, part...)
		if terminated {
			return raw, nil
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF && len(raw) != 0 {
			return nil, fmt.Errorf("%w: missing newline delimiter", ErrFrame)
		}
		return nil, err
	}
}
