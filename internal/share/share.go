// Package share is the versioned file format behind `commandem share`: a set
// of squadron templates, agent definitions and Loadouts that can be handed to
// another machine. It is pure (no store access): the verb gathers and writes.
//
// Export strips what is personal to this machine (account names, picture and
// workbench fields, absolute paths) and refuses when the secret scanner still
// finds a credential. Import validates every item with the owning package's
// own validator before anything is written, and never runs an imported
// command.
package share

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/injectscan"
	"github.com/CommandemAI/commandem/internal/loadout"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/swarmtemplate"
)

const (
	// Schema names the file; Version is the newest format this binary writes
	// and reads. A newer file is refused, never half-read.
	Schema  = "commandem.share"
	Version = 1
	// MaxFileBytes caps an import file; a larger one is refused unread.
	MaxFileBytes = 1 << 20

	KindTemplate   = "template"
	KindDefinition = "definition"
	KindLoadout    = "loadout"
)

// Item is one shared object. Body is the object's own text (TOML for a
// template or definition, JSON for a Loadout); SHA256 is the hex digest of
// Body, so an edited or truncated item is caught item by item.
type Item struct {
	Name     string
	Version  int
	Revision string
	SHA256   string
	Body     string
}

// File is the decoded share document.
type File struct {
	Schema           string
	Version          int
	ExportedAt       string
	CommandemVersion string
	Templates        []Item
	Definitions      []Item
	Loadouts         []Item
}

// Sum is the digest recorded for a body.
func Sum(body string) string {
	h := sha256.Sum256([]byte(body))
	return hex.EncodeToString(h[:])
}

// ---------------------------------------------------------------- stripping

// dropKeys are fields that only mean something on the exporting machine.
var dropKeys = map[string]bool{
	"account": true, "picture": true, "avatar": true,
	"working_dir": true, "workbench": true, "workbench_dir": true,
}

const pathTail = "[^\\s\"'`)>,;\\]]"

// pathRE finds absolute and home-relative paths inside prose. Group 1 is the
// character before the path (kept); group 2 is the path.
var pathRE = regexp.MustCompile(`(^|[^\w./~:-])((?:/(?:Users|home|private|var|tmp|opt|Volumes|etc|usr|root|mnt|Library|Applications)(?:/` + pathTail + `*)?)|(?:~/` + pathTail + `*)|(?:[A-Za-z]:\\` + pathTail + `*))`)

// StripPaths replaces absolute paths in s with <path> and reports how many.
func StripPaths(s string) (string, int) {
	n := 0
	out := pathRE.ReplaceAllStringFunc(s, func(m string) string {
		sub := pathRE.FindStringSubmatch(m)
		n++
		return sub[1] + "<path>"
	})
	return out, n
}

func walk(v any, path string, stripped *[]string) any {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(t))
		for _, k := range keys {
			child := path + "." + k
			if path == "" {
				child = k
			}
			if s, isStr := t[k].(string); isStr && dropKeys[k] {
				_ = s
				*stripped = append(*stripped, "removed "+child)
				continue
			}
			out[k] = walk(t[k], child, stripped)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(t))
		for i, e := range t {
			out[i] = walk(e, fmt.Sprintf("%s[%d]", path, i), stripped).(map[string]any)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = walk(e, fmt.Sprintf("%s[%d]", path, i), stripped)
		}
		return out
	case string:
		clean, n := StripPaths(t)
		if n > 0 {
			*stripped = append(*stripped, fmt.Sprintf("replaced %d absolute path(s) in %s", n, path))
		}
		return clean
	}
	return v
}

// SanitizeTemplate strips a stored template. When nothing needed stripping the
// original bytes are kept exactly. The result must still parse.
func SanitizeTemplate(raw []byte) (string, []string, error) {
	var m map[string]any
	if _, err := toml.Decode(string(raw), &m); err != nil {
		return "", nil, fmt.Errorf("read template: %w", err)
	}
	var stripped []string
	clean := walk(m, "", &stripped).(map[string]any)
	if len(stripped) == 0 {
		return string(raw), nil, nil
	}
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(clean); err != nil {
		return "", nil, fmt.Errorf("re-encode template: %w", err)
	}
	if _, err := swarmtemplate.Parse(b.Bytes()); err != nil {
		return "", nil, fmt.Errorf("template no longer valid after stripping: %w", err)
	}
	return b.String(), stripped, nil
}

// SanitizeDefinition strips a stored definition (any of its three encodings)
// and returns it as TOML.
func SanitizeDefinition(raw []byte, format agentdef.Format) (string, []string, error) {
	obj, err := agentdef.DecodeObject(raw, format)
	if err != nil {
		return "", nil, fmt.Errorf("read definition: %w", err)
	}
	var stripped []string
	clean := walk(obj, "", &stripped).(map[string]any)
	if len(stripped) == 0 && format == agentdef.FormatTOML {
		return string(raw), nil, nil
	}
	out, err := agentdef.EncodeObject(clean, agentdef.FormatTOML)
	if err != nil {
		return "", nil, err
	}
	if _, err := agentdef.Decode(out, agentdef.FormatTOML); err != nil {
		return "", nil, fmt.Errorf("definition no longer valid after stripping: %w", err)
	}
	return string(out), stripped, nil
}

// SanitizeLoadout strips a Loadout: no id (the importing app assigns one), no
// built-in mark, no account, paths removed from the ask note.
func SanitizeLoadout(l loadout.Loadout) (string, []string, error) {
	var stripped []string
	if l.Account != "" {
		stripped = append(stripped, "removed account")
		l.Account = ""
	}
	l.ID, l.BuiltIn, l.AskInvalid = "", false, ""
	if l.Ask != nil {
		a := *l.Ask
		fix := func(s, where string) string {
			c, n := StripPaths(s)
			if n > 0 {
				stripped = append(stripped, fmt.Sprintf("replaced %d absolute path(s) in %s", n, where))
			}
			return c
		}
		a.When = fix(a.When, "ask.when")
		a.AskFor = append([]string(nil), a.AskFor...)
		a.NeverAsk = append([]string(nil), a.NeverAsk...)
		for i := range a.AskFor {
			a.AskFor[i] = fix(a.AskFor[i], fmt.Sprintf("ask.ask_for[%d]", i))
		}
		for i := range a.NeverAsk {
			a.NeverAsk[i] = fix(a.NeverAsk[i], fmt.Sprintf("ask.never_ask[%d]", i))
		}
		l.Ask = &a
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return "", nil, err
	}
	return string(b), stripped, nil
}

// SecretHits names every credential-shaped line in body without echoing it.
func SecretHits(body string) []string {
	var hits []string
	for _, f := range secrets.Scan(body) {
		hits = append(hits, fmt.Sprintf("line %d looks like a %s", f.Line, f.Kind))
	}
	if len(hits) == 0 {
		if _, n := secrets.Redact(body); n > 0 {
			hits = append(hits, fmt.Sprintf("%d value(s) look like a credential", n))
		}
	}
	return hits
}

// ---------------------------------------------------------------- the file

// Encode renders the file in the given encoding.
func Encode(f File, format agentdef.Format) ([]byte, error) {
	items := func(list []Item) []any {
		out := make([]any, 0, len(list))
		for _, it := range list {
			m := map[string]any{"name": it.Name, "sha256": it.SHA256, "body": it.Body}
			if it.Version > 0 {
				m["version"] = int64(it.Version)
			}
			if it.Revision != "" {
				m["revision"] = it.Revision
			}
			out = append(out, m)
		}
		return out
	}
	obj := map[string]any{
		"schema": Schema, "version": int64(f.Version),
		"exported_at": f.ExportedAt, "commandem_version": f.CommandemVersion,
	}
	if len(f.Templates) > 0 {
		obj["templates"] = items(f.Templates)
	}
	if len(f.Definitions) > 0 {
		obj["definitions"] = items(f.Definitions)
	}
	if len(f.Loadouts) > 0 {
		obj["loadouts"] = items(f.Loadouts)
	}
	out, err := agentdef.EncodeObject(obj, format)
	if err != nil {
		return nil, err
	}
	if len(out) > MaxFileBytes {
		return nil, fmt.Errorf("share file would be %d bytes, over the %d byte limit; export fewer items", len(out), MaxFileBytes)
	}
	return out, nil
}

// NewFile stamps a header.
func NewFile(commandemVersion string, now time.Time) File {
	return File{Schema: Schema, Version: Version, ExportedAt: now.UTC().Format(time.RFC3339), CommandemVersion: commandemVersion}
}

// Decode parses a share file's header and items. It checks size, schema and
// version (a newer file is refused) but not item contents: see Validate.
func Decode(data []byte, format agentdef.Format) (File, error) {
	if len(data) > MaxFileBytes {
		return File{}, fmt.Errorf("share file is larger than %d bytes", MaxFileBytes)
	}
	obj, err := agentdef.DecodeObject(data, format)
	if err != nil {
		return File{}, fmt.Errorf("read share file: %w", err)
	}
	f := File{}
	if s, _ := obj["schema"].(string); s != Schema {
		return File{}, fmt.Errorf("not a %s file (schema %q)", Schema, s)
	}
	f.Schema = Schema
	n, ok := obj["version"].(json.Number)
	if !ok {
		return File{}, fmt.Errorf("share file has no version")
	}
	v, err := n.Int64()
	if err != nil || v < 1 {
		return File{}, fmt.Errorf("share file version %q is not valid", n.String())
	}
	if v > Version {
		return File{}, fmt.Errorf("share file is version %d; this binary reads up to version %d (update commandem)", v, Version)
	}
	f.Version = int(v)
	f.ExportedAt, _ = obj["exported_at"].(string)
	f.CommandemVersion, _ = obj["commandem_version"].(string)
	known := map[string]bool{"schema": true, "version": true, "exported_at": true, "commandem_version": true, "templates": true, "definitions": true, "loadouts": true}
	var unknown []string
	for k := range obj {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return File{}, fmt.Errorf("share file has item lists this binary cannot import (%s); refusing rather than dropping them silently", strings.Join(unknown, ", "))
	}
	for _, spec := range []struct {
		key string
		dst *[]Item
	}{{"templates", &f.Templates}, {"definitions", &f.Definitions}, {"loadouts", &f.Loadouts}} {
		raw, present := obj[spec.key]
		if !present {
			continue
		}
		list, ok := raw.([]any)
		if !ok {
			return File{}, fmt.Errorf("%s must be a list", spec.key)
		}
		for i, e := range list {
			m, ok := e.(map[string]any)
			if !ok {
				return File{}, fmt.Errorf("%s[%d] must be a table", spec.key, i)
			}
			it := Item{}
			it.Name, _ = m["name"].(string)
			it.SHA256, _ = m["sha256"].(string)
			it.Body, _ = m["body"].(string)
			it.Revision, _ = m["revision"].(string)
			if vn, ok := m["version"].(json.Number); ok {
				if iv, err := vn.Int64(); err == nil {
					it.Version = int(iv)
				}
			}
			*spec.dst = append(*spec.dst, it)
		}
	}
	return f, nil
}

// ---------------------------------------------------------------- validation

// Problem is one reason an item cannot be imported, naming the item.
type Problem struct {
	Kind, Name, Reason string
}

func (p Problem) String() string {
	return fmt.Sprintf("%s %q: %s", p.Kind, p.Name, p.Reason)
}

// Checked is an item that passed validation.
type Checked struct {
	Kind     string
	Name     string
	Item     Item
	Loadout  *loadout.Loadout
	Warnings []string
}

// Validate checks every item with the owning package's validator, the item's
// own digest, the secret scanner and the injection scanner (high severity
// refuses; lower severity is a warning). It collects every problem so one
// run names all of them. Nothing is written or run.
func Validate(f File) ([]Checked, []Problem) {
	var ok []Checked
	var bad []Problem
	check := func(kind string, list []Item, validate func(Item) (*loadout.Loadout, error)) {
		seen := map[string]bool{}
		for i, it := range list {
			name := it.Name
			if name == "" {
				name = fmt.Sprintf("#%d", i+1)
			}
			fail := func(format string, a ...any) { bad = append(bad, Problem{kind, name, fmt.Sprintf(format, a...)}) }
			if it.Name == "" {
				fail("has no name")
				continue
			}
			if seen[it.Name] {
				fail("appears twice in the file")
				continue
			}
			seen[it.Name] = true
			if Sum(it.Body) != it.SHA256 {
				fail("sha256 does not match its body (edited or damaged since export)")
				continue
			}
			if hits := SecretHits(it.Body); len(hits) > 0 {
				fail("contains what looks like a credential (%s); refusing", strings.Join(hits, "; "))
				continue
			}
			var warns []string
			high := false
			for _, finding := range injectscan.Scan(it.Body) {
				if finding.Severity == injectscan.SeverityHigh {
					fail("contains likely prompt injection (%s); refusing", finding.Rule)
					high = true
					break
				}
				warns = append(warns, "injection signal "+finding.Rule+" ("+finding.Severity.String()+")")
			}
			if high {
				continue
			}
			l, err := validate(it)
			if err != nil {
				fail("%v", err)
				continue
			}
			ok = append(ok, Checked{Kind: kind, Name: it.Name, Item: it, Loadout: l, Warnings: warns})
		}
	}
	check(KindTemplate, f.Templates, func(it Item) (*loadout.Loadout, error) {
		t, err := swarmtemplate.Parse([]byte(it.Body))
		if err != nil {
			return nil, err
		}
		if t.Name != it.Name {
			return nil, fmt.Errorf("body names the template %q, not %q", t.Name, it.Name)
		}
		return nil, nil
	})
	check(KindDefinition, f.Definitions, func(it Item) (*loadout.Loadout, error) {
		d, err := agentdef.Decode([]byte(it.Body), agentdef.FormatTOML)
		if err != nil {
			return nil, err
		}
		if d.Slug != it.Name {
			return nil, fmt.Errorf("body has slug %q, not %q", d.Slug, it.Name)
		}
		return nil, nil
	})
	check(KindLoadout, f.Loadouts, func(it Item) (*loadout.Loadout, error) {
		var l loadout.Loadout
		dec := json.NewDecoder(strings.NewReader(it.Body))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&l); err != nil {
			return nil, fmt.Errorf("not a Loadout: %w", err)
		}
		if l.Name != it.Name {
			return nil, fmt.Errorf("body names the Loadout %q, not %q", l.Name, it.Name)
		}
		if strings.TrimSpace(l.Agent) == "" {
			return nil, fmt.Errorf("agent is required")
		}
		if _, err := loadout.ResolveMode(l.PermissionMode); err != nil {
			return nil, err
		}
		if l.Ask != nil {
			if err := l.Ask.Validate(); err != nil {
				return nil, fmt.Errorf("ask note: %w", err)
			}
		}
		l.Account, l.BuiltIn = "", false
		return &l, nil
	})
	return ok, bad
}
