package agentattribution

import (
	"bytes"
	"encoding/json"
	"sort"
	"unicode/utf8"
)

type jsonNode struct {
	start, end int
	kind       byte
	members    map[string]*jsonNode
	text       string
}
type jsonParser struct {
	raw []byte
	pos int
}

func safe(reason Reason) error { return SafeError{Reason: reason} }

func parseSettings(raw []byte) (*jsonNode, error) {
	if int64(len(raw)) > MaxSettingsBytes {
		return nil, safe(LimitExceeded)
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, safe(InvalidJSON)
	}
	p := jsonParser{raw: raw}
	n, err := p.value(1)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.pos != len(raw) {
		return nil, safe(InvalidJSON)
	}
	if n.kind != '{' {
		return nil, safe(InvalidShape)
	}
	return n, nil
}

func (p *jsonParser) space() {
	for p.pos < len(p.raw) && bytes.IndexByte([]byte(" \t\r\n"), p.raw[p.pos]) >= 0 {
		p.pos++
	}
}
func (p *jsonParser) stringValue() (string, error) {
	start := p.pos
	p.pos++
	for p.pos < len(p.raw) {
		b := p.raw[p.pos]
		p.pos++
		if b == '\\' {
			p.pos++
		} else if b == '"' {
			var value string
			if json.Unmarshal(p.raw[start:p.pos], &value) != nil {
				return "", safe(InvalidJSON)
			}
			return value, nil
		}
	}
	return "", safe(InvalidJSON)
}
func (p *jsonParser) value(depth int) (*jsonNode, error) {
	if depth > MaxSettingsDepth {
		return nil, safe(LimitExceeded)
	}
	p.space()
	if p.pos >= len(p.raw) {
		return nil, safe(InvalidJSON)
	}
	n := &jsonNode{start: p.pos, kind: p.raw[p.pos]}
	switch n.kind {
	case '{':
		n.members = make(map[string]*jsonNode)
		p.pos++
		p.space()
		for p.pos < len(p.raw) && p.raw[p.pos] != '}' {
			if p.raw[p.pos] != '"' {
				return nil, safe(InvalidJSON)
			}
			key, err := p.stringValue()
			if err != nil {
				return nil, err
			}
			if _, exists := n.members[key]; exists {
				return nil, safe(InvalidJSON)
			}
			p.space()
			if p.pos >= len(p.raw) || p.raw[p.pos] != ':' {
				return nil, safe(InvalidJSON)
			}
			p.pos++
			child, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			n.members[key] = child
			p.space()
			if p.raw[p.pos] != ',' {
				break
			}
			p.pos++
			p.space()
		}
		if p.pos >= len(p.raw) || p.raw[p.pos] != '}' {
			return nil, safe(InvalidJSON)
		}
		p.pos++
	case '[':
		p.pos++
		p.space()
		for p.pos < len(p.raw) && p.raw[p.pos] != ']' {
			if _, err := p.value(depth + 1); err != nil {
				return nil, err
			}
			p.space()
			if p.raw[p.pos] != ',' {
				break
			}
			p.pos++
		}
		if p.pos >= len(p.raw) || p.raw[p.pos] != ']' {
			return nil, safe(InvalidJSON)
		}
		p.pos++
	case '"':
		value, err := p.stringValue()
		if err != nil {
			return nil, err
		}
		n.text = value
	default:
		for p.pos < len(p.raw) && bytes.IndexByte([]byte(",]} \t\r\n"), p.raw[p.pos]) < 0 {
			p.pos++
		}
	}
	n.end = p.pos
	return n, nil
}

func leaf(n *jsonNode) (ConfiguredState, error) {
	if n == nil {
		return ConfigDefault, nil
	}
	if n.kind != '"' {
		return ConfigUnknown, safe(InvalidShape)
	}
	if n.text == "" {
		return ConfigDisabled, nil
	}
	return ConfigCustom, nil
}

func claudeStates(raw []byte, version VersionEvidence) (ConfiguredState, ConfiguredState, error) {
	root, err := parseSettings(raw)
	if err != nil {
		return ConfigUnknown, ConfigUnknown, err
	}
	modern, legacy := root.members["attribution"], root.members["includeCoAuthoredBy"]
	if legacy != nil && string(raw[legacy.start:legacy.end]) != "true" && string(raw[legacy.start:legacy.end]) != "false" {
		return ConfigUnknown, ConfigUnknown, safe(InvalidShape)
	}
	if modern != nil {
		if string(raw[modern.start:modern.end]) == "false" {
			if version.State != Known || version.Prerelease || !atLeast(version.Version, Version{2, 1, 281}) {
				return ConfigUnknown, ConfigUnknown, safe(VersionUnsupported)
			}
			return ConfigDisabled, ConfigDisabled, nil
		}
		if modern.kind != '{' {
			return ConfigUnknown, ConfigUnknown, safe(InvalidShape)
		}
		if modern.members["commit"] != nil || modern.members["pr"] != nil {
			commit, e := leaf(modern.members["commit"])
			if e != nil {
				return ConfigUnknown, ConfigUnknown, e
			}
			pr, e := leaf(modern.members["pr"])
			return commit, pr, e
		}
	}
	if legacy != nil && string(raw[legacy.start:legacy.end]) == "false" {
		return ConfigDisabled, ConfigDisabled, nil
	}
	return ConfigDefault, ConfigDefault, nil
}

type spanEdit struct {
	start, end int
	value      []byte
}

// claudeReplacement changes only fixed requested text leaves. Unknown bytes,
// number tokens, sessionUrl and whitespace outside inserted spans stay exact.
func claudeReplacement(raw []byte) ([]byte, []LeafEdit, error) {
	if len(raw) == 0 {
		return []byte("{\"attribution\":{\"commit\":\"\",\"pr\":\"\"}}\n"), []LeafEdit{ClaudeCommitEmpty, ClaudePREmpty}, nil
	}
	root, err := parseSettings(raw)
	if err != nil {
		return nil, nil, err
	}
	modern := root.members["attribution"]
	if modern != nil && string(raw[modern.start:modern.end]) == "false" {
		return append([]byte(nil), raw...), []LeafEdit{}, nil
	}
	var patches []spanEdit
	var edits []LeafEdit
	if modern == nil {
		prefix := ""
		if len(root.members) != 0 {
			prefix = ","
		}
		patches = append(patches, spanEdit{root.end - 1, root.end - 1, []byte(prefix + "\"attribution\":{\"commit\":\"\",\"pr\":\"\"}")})
		edits = []LeafEdit{ClaudeCommitEmpty, ClaudePREmpty}
	} else {
		if modern.kind != '{' {
			return nil, nil, safe(InvalidShape)
		}
		var added []string
		for i, key := range []string{"commit", "pr"} {
			child := modern.members[key]
			if child == nil {
				added = append(added, "\""+key+"\":\"\"")
				edits = append(edits, LeafEdit(i+1))
			} else if child.kind != '"' {
				return nil, nil, safe(InvalidShape)
			} else if child.text != "" {
				patches = append(patches, spanEdit{child.start, child.end, []byte("\"\"")})
				edits = append(edits, LeafEdit(i+1))
			}
		}
		if len(added) > 0 {
			insertion := bytes.Join(func() [][]byte {
				r := make([][]byte, len(added))
				for i := range added {
					r[i] = []byte(added[i])
				}
				return r
			}(), []byte(","))
			if len(modern.members) != 0 {
				insertion = append([]byte(","), insertion...)
			}
			patches = append(patches, spanEdit{modern.end - 1, modern.end - 1, insertion})
		}
	}
	sort.Slice(patches, func(i, j int) bool { return patches[i].start > patches[j].start })
	out := append([]byte(nil), raw...)
	for _, patch := range patches {
		out = append(append(append([]byte(nil), out[:patch.start]...), patch.value...), out[patch.end:]...)
	}
	if int64(len(out)) > MaxSettingsBytes {
		return nil, nil, safe(LimitExceeded)
	}
	if _, err := parseSettings(out); err != nil {
		return nil, nil, err
	}
	return out, edits, nil
}
