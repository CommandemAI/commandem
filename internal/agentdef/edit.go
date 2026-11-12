package agentdef

import (
	"bytes"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/support"
	"go.yaml.in/yaml/v3"
)

// patchProjectStructured is PatchProject's YAML/JSON sibling to
// patchProjectTOML: same contract (same ScalarPatch keys, same
// ErrNewerSchema/ErrUnsupportedEdit surface, same cross-process lock
// discipline, same "unrequested field changed" guard), different mechanics.
// TOML edits surgically rewrite raw lines (tomledit); YAML edits mutate the
// parsed yaml.Node tree in place so comments -- attached to the node they
// annotate, not to a text line -- are never touched; JSON has no comments to
// preserve, so it re-encodes through the shared codec.
func (s *ProjectStore) patchProjectStructured(slug, path string, format Format, patch ScalarPatch, dry bool) (Definition, bool, error) {
	for key, value := range patch {
		if !patchValueOK(key, value) {
			return Definition{}, false, fmt.Errorf("%w: unsupported scalar patch %q", ErrUnsupportedEdit, key)
		}
	}
	if err := support.GuardTestWrite(path); err != nil {
		return Definition{}, false, err
	}
	unlock, err := strictRecordLock(path)
	if err != nil {
		return Definition{}, false, err
	}
	defer unlock()
	doc, err := readDocumentFormat(path, format)
	if err != nil {
		return Definition{}, false, err
	}
	if err := writableVersion(doc.Definition); err != nil {
		return Definition{}, false, err
	}
	if len(patch) == 0 {
		return doc.Definition, false, nil
	}
	data, err := applyStructuredPatch(doc.Data, format, patch)
	if err != nil {
		return Definition{}, false, err
	}
	def, err := Decode(data, format)
	if err != nil {
		return Definition{}, false, fmt.Errorf("%w: scalar patch cannot preserve this source form: %v", ErrUnsupportedEdit, err)
	}
	if def.Slug != slug {
		return Definition{}, false, fmt.Errorf("%w: scalar patch changed an unrequested field", ErrUnsupportedEdit)
	}
	// Mirror patchProjectTOML's before/expected/after guard: decode the
	// pre-edit and post-edit source into the generic wire object (the same
	// DecodeObject every encoding shares) and confirm only the requested
	// dotted paths moved. This is what catches a patch that accidentally
	// restructured a sibling field.
	before, err := DecodeObject(doc.Data, format)
	if err != nil {
		return Definition{}, false, err
	}
	expected := cloneGenericMap(before)
	for key, value := range patch {
		setMapValue(expected, strings.Split(key, "."), genericPatchValue(value))
	}
	after, err := DecodeObject(data, format)
	if err != nil {
		return Definition{}, false, err
	}
	if !reflect.DeepEqual(expected, after) {
		return Definition{}, false, fmt.Errorf("%w: scalar patch changed an unrequested field", ErrUnsupportedEdit)
	}
	if bytes.Equal(doc.Data, data) {
		return doc.Definition, false, nil
	}
	if dry {
		return def, true, nil
	}
	return def, true, writeOwnedAtomic(path, data)
}

func applyStructuredPatch(data []byte, format Format, patch ScalarPatch) ([]byte, error) {
	switch format {
	case FormatYAML:
		return applyYAMLPatch(data, patch)
	case FormatJSON:
		return applyJSONPatch(data, patch)
	default:
		return nil, fmt.Errorf("%w: unsupported agent encoding %q", ErrUnsupportedEdit, format)
	}
}

// applyYAMLPatch reuses codec.go's own YAML parse (decodeObject), which
// already rejects a multi-document source and hands back the root MAPPING
// node (not just the decoded generic value) -- exactly the node this
// mutates in place so every comment, anchor and unrelated key survives
// untouched.
func applyYAMLPatch(data []byte, patch ScalarPatch) ([]byte, error) {
	_, root, err := decodeObject(data, FormatYAML)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedEdit, err)
	}
	if root == nil || root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w: YAML agent source must be a mapping", ErrUnsupportedEdit)
	}
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := setYAMLScalarPath(root, strings.Split(key, "."), patch[key]); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// setYAMLScalarPath walks parts (a dotted ScalarPatch key, e.g.
// "model.id") through root, creating an intermediate mapping or the leaf
// node itself when a segment is absent, and sets the leaf's value in
// place. Only the leaf node's Kind/Tag/Value/Style are touched; everything
// else in the tree -- including that exact node's own comments if it
// already existed -- is left alone.
func setYAMLScalarPath(root *yaml.Node, parts []string, value any) error {
	node := root
	for i, part := range parts {
		if node.Kind != yaml.MappingNode {
			return fmt.Errorf("%w: %s is not a mapping", ErrUnsupportedEdit, strings.Join(parts[:i], "."))
		}
		last := i == len(parts)-1
		found := yamlMapValue(node, part)
		if found == nil {
			key := &yaml.Node{}
			key.SetString(part)
			var next *yaml.Node
			if last {
				next = &yaml.Node{}
			} else {
				next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			}
			node.Content = append(node.Content, key, next)
			found = next
		}
		if last {
			return setYAMLScalarValue(found, value)
		}
		node = found
	}
	return nil
}

func yamlMapValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		k := mapping.Content[i]
		if k.Kind == yaml.ScalarNode && k.Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// setYAMLScalarValue overwrites a leaf scalar node's value, preserving
// whatever HeadComment/LineComment/FootComment it already carries (those
// fields are never touched here) and normalizing Style the same way the
// TOML editor's EncString always emits a canonical quoted form rather than
// preserving the original quoting choice.
func setYAMLScalarValue(n *yaml.Node, value any) error {
	if n.Kind == yaml.AliasNode {
		return fmt.Errorf("%w: target is a YAML alias, not a plain scalar", ErrUnsupportedEdit)
	}
	if list, ok := value.([]string); ok {
		// A flat string list (tools.allow): replace the sequence's items in
		// place, keeping the node's own comments.
		if n.Kind != 0 && n.Kind != yaml.SequenceNode && !(n.Kind == yaml.ScalarNode && n.Tag == "!!null") {
			return fmt.Errorf("%w: target is not a list", ErrUnsupportedEdit)
		}
		n.Kind = yaml.SequenceNode
		n.Tag = "!!seq"
		n.Value = ""
		n.Style = 0
		n.Content = make([]*yaml.Node, 0, len(list))
		for _, item := range list {
			child := &yaml.Node{}
			child.SetString(item)
			if ambiguousYAMLString(child) {
				child.Style = yaml.DoubleQuotedStyle
			}
			n.Content = append(n.Content, child)
		}
		return nil
	}
	if n.Kind != 0 && n.Kind != yaml.ScalarNode {
		return fmt.Errorf("%w: target is not a scalar", ErrUnsupportedEdit)
	}
	switch v := value.(type) {
	case string:
		n.SetString(v)
		if ambiguousYAMLString(n) {
			n.Style = yaml.DoubleQuotedStyle
		} else {
			n.Style = 0
		}
	case bool:
		n.Kind = yaml.ScalarNode
		n.Tag = "!!bool"
		n.Value = strconv.FormatBool(v)
		n.Style = 0
	default:
		return fmt.Errorf("%w: unsupported scalar patch value %T", ErrUnsupportedEdit, value)
	}
	return nil
}

// applyJSONPatch has no comments to preserve, so it edits the generic wire
// object directly and re-encodes through the shared, canonicalizing
// EncodeObject -- JSON key order is not data (encoding/json always sorts
// object keys), so this needs no node-level surgery.
func applyJSONPatch(data []byte, patch ScalarPatch) ([]byte, error) {
	obj, _, err := decodeObject(data, FormatJSON)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedEdit, err)
	}
	for key, value := range patch {
		setMapValue(obj, strings.Split(key, "."), genericPatchValue(value))
	}
	out, err := EncodeObject(obj, FormatJSON)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedEdit, err)
	}
	return out, nil
}

func cloneGenericMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for key, value := range src {
		if child, ok := value.(map[string]any); ok {
			out[key] = cloneGenericMap(child)
			continue
		}
		out[key] = value
	}
	return out
}
