package agentcapabilities

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// MaxDeclarationBytes includes whitespace and escaping. It accommodates the
// typed contract's maximal canonical metadata, including six-byte JSON escapes,
// while refusing unbounded alternate encodings. Decode accepts bytes, not files.
const MaxDeclarationBytes = 512 * 1024

// MaxDeclarationDepth counts containers: declaration, claims array, claim,
// evidence. No valid declaration needs a fifth object or array level.
const MaxDeclarationDepth = 4

var ErrDecode = errors.New("invalid agent capability encoding")

// Decode accepts one bounded, strict schema-versioned declaration. All fields
// must be explicitly present with their exact JSON names and types; null,
// unknown fields, duplicates and repaired Unicode are not accepted. Existing
// Declaration.Validate then checks the entire typed record. Any refusal returns
// a zero declaration and fixed diagnostics without caller-supplied text.
//
// Supplied evidence remains provenance, not authenticated proof or permission
// authority. This function does not open evidence, launch agents, resolve state
// or enable a runtime/catalog operation.
func Decode(raw []byte) (Declaration, error) {
	if len(raw) == 0 || len(raw) > MaxDeclarationBytes {
		return Declaration{}, decodeRefusal("byte limit")
	}
	if !utf8.Valid(raw) || !declarationEscapedUnicode(raw) {
		return Declaration{}, decodeRefusal("unicode")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := walkDeclarationJSON(d, wireDeclaration, 0); err != nil {
		return Declaration{}, err
	}
	if _, err := d.Token(); err != io.EOF {
		return Declaration{}, decodeRefusal("trailing data")
	}
	var declaration Declaration
	if err := json.Unmarshal(raw, &declaration); err != nil {
		return Declaration{}, decodeRefusal("typed JSON")
	}
	if err := declaration.Validate(); err != nil {
		return Declaration{}, fmt.Errorf("%w: typed declaration: %w", ErrDecode, err)
	}
	return declaration, nil
}

func decodeRefusal(reason string) error { return fmt.Errorf("%w: %s", ErrDecode, reason) }

type wireKind uint8

const (
	wireDeclaration wireKind = iota
	wireScope
	wireClaims
	wireClaim
	wireEvidence
	wireString
	wireInteger
	wireBoolean
)

// Exact JSON names are deliberate: encoding/json's case-insensitive struct
// matching alone would accept an unreviewed spelling of the schema.
var declarationWireFields = map[wireKind]map[string]wireKind{
	wireDeclaration: {"schema_version": wireInteger, "scope": wireScope, "claims": wireClaims},
	wireScope: {
		"engine": wireString, "vendor_version": wireString, "transport": wireString,
		"protocol_version": wireString, "adapter_revision": wireString,
		"profile": wireString, "platform": wireString,
	},
	wireClaim: {"capability": wireString, "level": wireString, "detail": wireString, "evidence": wireEvidence},
	wireEvidence: {
		"basis": wireString, "reference": wireString,
		"artifact_sha256": wireString, "delivered": wireBoolean,
	},
}

func walkDeclarationJSON(d *json.Decoder, kind wireKind, depth int) error {
	token, err := d.Token()
	if err != nil {
		return decodeRefusal("JSON")
	}
	delimiter, container := token.(json.Delim)
	if !container {
		switch kind {
		case wireString:
			if _, ok := token.(string); ok {
				return nil
			}
		case wireInteger:
			if n, ok := token.(json.Number); ok && !strings.ContainsAny(string(n), ".eE") {
				return nil
			}
		case wireBoolean:
			if _, ok := token.(bool); ok {
				return nil
			}
		}
		return decodeRefusal("type")
	}
	depth++
	if depth > MaxDeclarationDepth {
		return decodeRefusal("depth limit")
	}
	if kind == wireClaims {
		if delimiter != '[' {
			return decodeRefusal("type")
		}
		count := 0
		for d.More() {
			count++
			if count > len(Capabilities()) {
				return decodeRefusal("claim limit")
			}
			if err := walkDeclarationJSON(d, wireClaim, depth); err != nil {
				return err
			}
		}
		end, err := d.Token()
		if err != nil || end != json.Delim(']') {
			return decodeRefusal("JSON")
		}
		return nil
	}
	fields, object := declarationWireFields[kind]
	if delimiter != '{' || !object {
		return decodeRefusal("type")
	}
	seen := make(map[string]bool, len(fields))
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return decodeRefusal("JSON")
		}
		name, ok := token.(string)
		if !ok {
			return decodeRefusal("JSON")
		}
		if seen[name] {
			return decodeRefusal("duplicate field")
		}
		seen[name] = true
		childKind, known := fields[name]
		if !known {
			return decodeRefusal("unknown field")
		}
		if err := walkDeclarationJSON(d, childKind, depth); err != nil {
			return err
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return decodeRefusal("JSON")
	}
	if len(seen) != len(fields) {
		return decodeRefusal("missing field")
	}
	return nil
}

// encoding/json replaces lone surrogate escapes with U+FFFD. Check raw string
// escapes before decoding names, identities or metadata so that replacement
// cannot erase a malformed input or collapse two distinct keys.
func declarationEscapedUnicode(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw) {
			return false
		}
		if raw[i] != 'u' {
			continue
		}
		high, ok := declarationHex4(raw, i+1)
		if !ok {
			return false
		}
		i += 4
		if high >= 0xdc00 && high <= 0xdfff {
			return false
		}
		if high >= 0xd800 && high <= 0xdbff {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			low, ok := declarationHex4(raw, i+3)
			if !ok || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return true
}

func declarationHex4(raw []byte, at int) (uint16, bool) {
	if at+4 > len(raw) {
		return 0, false
	}
	var n uint16
	for _, c := range raw[at : at+4] {
		n <<= 4
		switch {
		case c >= '0' && c <= '9':
			n += uint16(c - '0')
		case c >= 'a' && c <= 'f':
			n += uint16(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			n += uint16(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return n, true
}
