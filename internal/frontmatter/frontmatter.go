// Package frontmatter locates and strictly decodes the manifest block that
// wraps commandem's two marketplace artifacts: a recipe .md
// (internal/recipe) and a plugin .plugin script (internal/recipehub). Owner
// decision D1 (2026-10-13, the agent builder design note (internal) section 1.1) added a
// second accepted delimiter: `---` YAML front matter (the Claude skill /
// agent convention) alongside the original `+++` TOML (Hugo convention),
// both decoding into the SAME Go manifest struct. This package is the one
// place either delimiter is recognized, so the recipe and plugin parsers
// (and nothing else) share one answer to "where does the block start and
// end" and one answer to "how strict is YAML decoding".
package frontmatter

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Format names which delimiter wrapped a front-matter block.
type Format int

const (
	TOML Format = iota
	YAML
)

// tomlBlockRe / yamlBlockRe each anchor the OPENING delimiter to the very
// first byte of the artifact (\A) and require the CLOSING delimiter alone on
// its own line. Peel below calls these exactly once, against the whole raw
// artifact, before anything is known about where the block ends -- so this
// is the only place either pattern is evaluated. A script or template body
// that happens to start a later line with `---` (a shell heredoc marker, a
// markdown horizontal rule) is never rescanned for a second block, because
// nothing ever calls Peel again on the remainder: a plugin's script is
// required (by ParsePluginArtifact, after Peel returns) to start with a `#!`
// shebang, which can never be `---`, and a recipe's template is never
// re-peeled after its one leading block is stripped. See frontmatter_test.go
// TestPeelNeverRescansTheRemainder for the pinned case: a `+++` manifest
// followed by a script/body whose first line is literally `---` is returned
// unstripped, verbatim, as part of the remainder.
var (
	tomlBlockRe = regexp.MustCompile(`(?s)\A\+\+\+[ \t]*\n(.*?)\n\+\+\+[ \t]*\n`)
	yamlBlockRe = regexp.MustCompile(`(?s)\A---[ \t]*\n(.*?)\n---[ \t]*\n`)
)

// Peel finds a leading TOML or YAML front-matter block at the very start of
// raw. It returns the format, the RAW (still-encoded) block body text with
// delimiters stripped, and the remainder of raw after the closing delimiter.
// ok is false when raw starts with neither delimiter -- including the common
// case of a document that opens with a single `---` (a markdown thematic
// break) but has no second standalone `---` line anywhere: the regex never
// matches, so the whole input is returned as rest, byte for byte, exactly as
// if this package did not exist. That symmetric non-match is the main
// defense against the horizontal-rule collision; it cannot catch every case
// (a document that legitimately opens with two separate thematic breaks is
// the same irreducible ambiguity Jekyll/Hugo accept), which is why TOML
// stays the safer choice for a recipe whose body needs to open with `---`.
func Peel(raw string) (format Format, block string, rest string, ok bool) {
	if m := tomlBlockRe.FindStringSubmatch(raw); m != nil {
		return TOML, m[1], raw[len(m[0]):], true
	}
	if m := yamlBlockRe.FindStringSubmatch(raw); m != nil {
		return YAML, m[1], raw[len(m[0]):], true
	}
	return 0, "", raw, false
}

// DecodeYAML strictly decodes a YAML front-matter block (the body Peel
// returned, NOT including delimiters) into out, a pointer to a struct whose
// fields carry `yaml:"..."` tags. It refuses the Norway problem: an
// unquoted yes/no/on/off/true/false/null, or a bare number, is rejected
// wherever the schema expects a string, instead of being silently coerced
// (plain yaml.Unmarshal does coerce it -- confirmed empirically against
// this exact dependency version before writing this package: decoding
// `stack: no` into a `Stack string` field yields Stack == "no" with no
// error). This mirrors internal/agentdef/codec.go's strict scalar-typing
// precedent (checkYAMLType / ambiguousYAMLString), reimplemented at the
// smaller scale these marketplace manifests need (no maps, no interfaces,
// no agentdef-schema-specific concerns) rather than exported from that
// package: codec.go's checker is shaped around agentdef.Definition and
// agentdef is a separate, independently-evolving unit.
//
// An empty block (`+++\n+++\n` or `---\n---\n`) decodes to a zero-value out
// with no error, matching toml.Decode's handling of an empty TOML block --
// the "absent frontmatter" and "empty frontmatter" cases both read as "no
// facets", not an error. A block that is valid YAML but not a mapping (a
// bare scalar, a sequence) is reported as an error so the caller can apply
// its own malformed-is-non-fatal policy, same as a TOML decode error.
func DecodeYAML(data []byte, out any) error {
	v := reflect.ValueOf(out)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("frontmatter: DecodeYAML target must be a non-nil pointer to a struct")
	}

	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil {
		if err == io.EOF {
			return nil // empty block: zero-value out, no facets, no error
		}
		return fmt.Errorf("decode YAML front matter: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("YAML front matter must contain exactly one document")
	}
	if len(doc.Content) != 1 {
		return fmt.Errorf("YAML front matter must be a mapping")
	}
	n := doc.Content[0]
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("YAML front matter must be a mapping, not %s", kindName(n))
	}

	if err := checkYAMLStruct(n, v.Elem().Type(), ""); err != nil {
		return err
	}
	// The type check above already ruled out every scalar ambiguity a plain
	// decode would otherwise mishandle, so letting the library populate the
	// struct is safe and avoids a second hand-rolled value-assignment pass.
	if err := n.Decode(out); err != nil {
		return fmt.Errorf("decode YAML front matter: %w", err)
	}
	return nil
}

func kindName(n *yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		return "a scalar"
	case yaml.SequenceNode:
		return "a sequence"
	default:
		return "that shape"
	}
}

// yamlFieldName resolves the wire key a struct field binds to: its `yaml`
// tag name (before any comma option), or the lower-cased Go field name when
// no tag is present. A tag of "-" or an unexported field binds to nothing.
func yamlFieldName(f reflect.StructField) (string, bool) {
	if f.PkgPath != "" { // unexported
		return "", false
	}
	tag, ok := f.Tag.Lookup("yaml")
	if ok {
		name := strings.Split(tag, ",")[0]
		if name == "-" {
			return "", false
		}
		if name != "" {
			return name, true
		}
	}
	return strings.ToLower(f.Name), true
}

func yamlFieldTypes(t reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		if name, ok := yamlFieldName(t.Field(i)); ok {
			fields[name] = t.Field(i).Type
		}
	}
	return fields
}

// checkYAMLStruct walks a mapping node's keys against t's yaml-tagged
// fields. A key with no matching field is admitted as data (ignored here,
// same as internal/agentdef/codec.go's "unknown fields survive" contract)
// rather than refused -- these are marketplace manifests other tooling may
// extend, not a closed wire format.
func checkYAMLStruct(n *yaml.Node, t reflect.Type, path string) error {
	fields := yamlFieldTypes(t)
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
			return fmt.Errorf("%s: mapping key at line %d must be a string", fieldPathOrRoot(path), key.Line)
		}
		ft, ok := fields[key.Value]
		if !ok {
			continue
		}
		if err := checkYAMLField(value, ft, fieldPath(path, key.Value)); err != nil {
			return err
		}
	}
	return nil
}

func fieldPathOrRoot(path string) string {
	if path == "" {
		return "front matter"
	}
	return path
}

func fieldPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// checkYAMLField enforces one field's expected Go kind against the node the
// YAML parser actually produced, refusing an ambiguous scalar rather than
// letting the library's own implicit-typing resolver pick a type the schema
// did not ask for.
func checkYAMLField(n *yaml.Node, t reflect.Type, path string) error {
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	if t.Kind() == reflect.Pointer {
		if n.ShortTag() == "!!null" {
			return nil
		}
		return checkYAMLField(n, t.Elem(), path)
	}
	switch t.Kind() {
	case reflect.String:
		if n.Kind != yaml.ScalarNode || ambiguousYAMLString(n) {
			return fmt.Errorf("%s must be a YAML string; quote the value as %s", path, strconv.Quote(n.Value))
		}
	case reflect.Bool:
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!bool" {
			return fmt.Errorf("%s must be a YAML boolean", path)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!int" {
			return fmt.Errorf("%s must be a YAML integer", path)
		}
	case reflect.Slice:
		if n.ShortTag() == "!!null" {
			return nil
		}
		if n.Kind != yaml.SequenceNode {
			return fmt.Errorf("%s must be an array", path)
		}
		for i, el := range n.Content {
			if err := checkYAMLField(el, t.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		if n.Kind != yaml.MappingNode {
			return fmt.Errorf("%s must be an object", path)
		}
		return checkYAMLStruct(n, t, path)
	default:
		return fmt.Errorf("frontmatter: unsupported field kind %s at %s", t.Kind(), path)
	}
	return nil
}

var plainNumericPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func quotedYAMLStyle(n *yaml.Node) bool {
	return n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle|yaml.LiteralStyle|yaml.FoldedStyle|yaml.TaggedStyle) != 0
}

// ambiguousYAMLString reports whether a scalar node, if coerced to a
// string, would silently change meaning from what the author plainly wrote
// -- the Norway problem (bare `no` parses as boolean false, so forcing it
// into a string field without the author's explicit quoting would be a
// guess, not a decode). A quoted value is never ambiguous: the author
// already disambiguated it.
func ambiguousYAMLString(n *yaml.Node) bool {
	if n.Kind != yaml.ScalarNode || quotedYAMLStyle(n) {
		return false
	}
	switch strings.ToLower(n.Value) {
	case "y", "yes", "n", "no", "on", "off", "true", "false", "null", "~":
		return true
	}
	return n.ShortTag() != "!!str" || plainNumericPattern.MatchString(n.Value)
}
