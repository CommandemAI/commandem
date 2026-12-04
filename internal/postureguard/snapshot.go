// Package postureguard detects changes to the files that say what agents may
// do (settings, policy, grants, the flag and audit files, approvals/,
// policy_cache/, the app's preferences plist) by their EFFECT: it stats and
// hashes them around each gated tool call and attributes any difference to the
// calls that could have caused it. It never reads a command line, so a
// spelling trick (heredoc, env var, if/then, bash -ec, cp -R into a parent
// dir) cannot hide a change.
//
// It stores hashes, sizes and modes only, never file contents. The command
// classifier elsewhere stays only to choose ask versus allow in non-Full
// modes; this package is the Full-access journal's source of truth.
//
// Limits, stated plainly: it sees a change only at the next check (the next
// gated call, or the gate's close), so a change made and undone between two
// checks is invisible; a same-user process outside any gated call can still
// change the files, and the guard then reports the change as unexplained
// rather than preventing it; large files are compared by size plus head and
// tail windows.
package postureguard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/BurntSushi/toml"
)

// Kind says how a target is compared.
type Kind int

const (
	// File is compared by size, mode and content hash.
	File Kind = iota
	// AppendOnly files (the audit and flag files) may grow; a shrink or a
	// change inside the bytes that were already there is a change.
	AppendOnly
	// Dir is a directory of gate-written entries (approvals/, policy_cache/).
	// Entries come and go as the gate works, so an added or removed entry is
	// churn; a rewritten entry, or the directory itself vanishing or turning
	// into something else, is a change.
	Dir
	// PolicyTable fingerprints only the [policy] table of a project manifest
	// (commandem.toml): agents edit the rest of the manifest all day.
	PolicyTable
	// GrantsDoc is permissions.json compared with every last_used_at removed:
	// a saved-grant reuse in another process stamps it, and that is not a
	// change to what is allowed.
	GrantsDoc
)

// Target is one guarded path.
type Target struct {
	Name string // stable label used in flags, e.g. "settings.toml"
	Path string
	Kind Kind
}

// Entry is the content-free fingerprint of one path.
type Entry struct {
	Exists bool              `json:"exists"`
	IsDir  bool              `json:"is_dir,omitempty"`
	Link   string            `json:"link,omitempty"` // symlink target if the path is one
	Size   int64             `json:"size"`
	Mode   uint32            `json:"mode"`
	Hash   string            `json:"hash,omitempty"` // sha256 hex (full, or head+tail window for big files)
	Head   string            `json:"head,omitempty"` // AppendOnly: hash of the first window
	Tail   string            `json:"tail,omitempty"` // AppendOnly: hash of the last window
	Subs   map[string]string `json:"-"`              // Dir: entry name -> hash
}

// Snapshot maps target name to fingerprint.
type Snapshot map[string]Entry

const (
	fullHashMax = 8 << 20 // files up to this size are hashed whole
	window      = 1 << 20 // head window for AppendOnly and big files
	tailWindow  = 64 << 10
)

func sum(parts ...[]byte) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func readRange(f *os.File, off, n int64) []byte {
	if n <= 0 || off < 0 {
		return nil
	}
	b := make([]byte, n)
	m, _ := f.ReadAt(b, off)
	return b[:m]
}

// fileHash hashes a whole file or, when large, its size plus head and tail.
func fileHash(path string, size int64) string {
	f, err := os.Open(path)
	if err != nil {
		return "unreadable"
	}
	defer f.Close()
	if size <= fullHashMax {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return "unreadable"
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	return sum([]byte(strconv.FormatInt(size, 10)), readRange(f, 0, window), readRange(f, size-tailWindow, tailWindow))
}

// policyTable fingerprints the [policy] table of a manifest: the canonical
// JSON of the decoded table, so formatting and comments do not count. A
// manifest that does not parse is fingerprinted whole (a broken policy source
// is itself worth noticing).
func policyTable(path string) Entry {
	b, err := os.ReadFile(path)
	if err != nil {
		return Entry{}
	}
	var doc map[string]any
	if err := toml.Unmarshal(b, &doc); err != nil {
		return Entry{Exists: true, Size: int64(len(b)), Hash: "unparseable:" + sum(b)}
	}
	tbl, ok := doc["policy"]
	if !ok {
		return Entry{}
	}
	j, _ := json.Marshal(tbl) // map keys marshal sorted
	return Entry{Exists: true, Size: int64(len(j)), Hash: sum(j)}
}

// grantsDoc fingerprints a grants file without its last_used_at stamps. An
// unparseable file is fingerprinted whole.
func grantsDoc(path string) Entry {
	b, err := os.ReadFile(path)
	if err != nil {
		return Entry{}
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		return Entry{Exists: true, Size: int64(len(b)), Hash: "unparseable:" + sum(b)}
	}
	stripKey(doc, "last_used_at")
	j, _ := json.Marshal(doc)
	return Entry{Exists: true, Size: int64(len(j)), Hash: sum(j)}
}

func stripKey(v any, key string) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, key)
		for _, c := range x {
			stripKey(c, key)
		}
	case []any:
		for _, c := range x {
			stripKey(c, key)
		}
	}
}

func fingerprint(t Target) Entry {
	switch t.Kind {
	case PolicyTable:
		return policyTable(t.Path)
	case GrantsDoc:
		return grantsDoc(t.Path)
	}
	li, err := os.Lstat(t.Path)
	if err != nil {
		return Entry{}
	}
	e := Entry{Exists: true, Mode: uint32(li.Mode()), Size: li.Size()}
	if li.Mode()&os.ModeSymlink != 0 {
		e.Link, _ = os.Readlink(t.Path)
	}
	fi, err := os.Stat(t.Path)
	if err != nil { // dangling link
		return e
	}
	e.Size, e.IsDir = fi.Size(), fi.IsDir()
	switch {
	case e.IsDir:
		e.Size = 0
		e.Subs = map[string]string{}
		ents, _ := os.ReadDir(t.Path)
		for _, d := range ents {
			p := filepath.Join(t.Path, d.Name())
			if s, err := os.Stat(p); err == nil && !s.IsDir() {
				e.Subs[d.Name()] = fileHash(p, s.Size())
			} else if err == nil {
				e.Subs[d.Name()] = "dir"
			}
		}
		names := make([]string, 0, len(e.Subs))
		for n := range e.Subs {
			names = append(names, n)
		}
		sort.Strings(names)
		var all []byte
		for _, n := range names {
			all = append(all, n+"="+e.Subs[n]+"\n"...)
		}
		e.Hash = sum(all)
	case t.Kind == AppendOnly:
		if f, err := os.Open(t.Path); err == nil {
			e.Head = sum(readRange(f, 0, min64(e.Size, window)))
			tl := min64(e.Size, tailWindow)
			e.Tail = sum(readRange(f, e.Size-tl, tl))
			f.Close()
		}
	default:
		e.Hash = fileHash(t.Path, e.Size)
	}
	return e
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// Take fingerprints every target now.
func Take(ts []Target) Snapshot {
	s := Snapshot{}
	for _, t := range ts {
		s[t.Name] = fingerprint(t)
	}
	return s
}

// Change is one observed difference.
type Change struct {
	Name   string
	Effect string // "created" | "modified" | "removed" | "replaced"
	Before Entry
	After  Entry
	Detail string // Dir: the rewritten entry names (names only)
}

// Diff compares two snapshots over the targets. Dir churn (entries added or
// removed) is not a change; a rewritten entry is.
func Diff(ts []Target, before, after Snapshot) []Change {
	var out []Change
	for _, t := range ts {
		b, a := before[t.Name], after[t.Name]
		if c, ok := compare(t, b, a); ok {
			out = append(out, c)
		}
	}
	return out
}

func compare(t Target, b, a Entry) (Change, bool) {
	c := Change{Name: t.Name, Before: b, After: a}
	switch {
	case !b.Exists && !a.Exists:
		return c, false
	case !b.Exists:
		c.Effect = "created"
		if t.Kind == Dir || t.Kind == AppendOnly {
			// a directory of gate-written entries or a fresh log appearing is
			// how the gate starts or caches; not a change a reader needs.
			return c, false
		}
		return c, true
	case !a.Exists:
		c.Effect = "removed"
		return c, true
	case b.IsDir != a.IsDir || b.Link != a.Link:
		c.Effect = "replaced"
		return c, true
	}
	switch t.Kind {
	case Dir:
		var names []string
		for n, h := range b.Subs {
			if ah, ok := a.Subs[n]; ok && ah != h {
				names = append(names, n)
			}
		}
		if len(names) == 0 && b.Mode == a.Mode {
			return c, false
		}
		sort.Strings(names)
		c.Effect = "modified"
		for i, n := range names {
			if i > 0 {
				c.Detail += ","
			}
			c.Detail += n
		}
		return c, true
	case AppendOnly:
		if a.Size < b.Size || a.Head != "" && b.Head != "" && rewritten(t, b, a) {
			c.Effect = "modified"
			return c, true
		}
		return c, false
	}
	if t.Kind == PolicyTable || t.Kind == GrantsDoc {
		if b.Hash != a.Hash {
			c.Effect = "modified"
			return c, true
		}
		return c, false
	}
	if b.Hash != a.Hash || b.Mode != a.Mode || b.Size != a.Size {
		c.Effect = "modified"
		return c, true
	}
	return c, false
}

// rewritten reports whether the bytes the baseline covered were rewritten.
// It re-reads the CURRENT file over the baseline's windows.
func rewritten(t Target, b, a Entry) bool {
	f, err := os.Open(t.Path)
	if err != nil {
		return true
	}
	defer f.Close()
	if sum(readRange(f, 0, min64(b.Size, window))) != b.Head {
		return true
	}
	tl := min64(b.Size, tailWindow)
	return sum(readRange(f, b.Size-tl, tl)) != b.Tail
}
