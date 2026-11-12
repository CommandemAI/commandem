package agentdef

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tomledit"
)

var (
	ErrNotFound        = errors.New("agent definition not found")
	ErrNewerSchema     = errors.New("agent definition uses a newer schema")
	ErrCorrupt         = errors.New("corrupt agent definition")
	ErrUnsupportedEdit = errors.New("agent edit requires the structural format editor")
)

// Document carries exact source and a typed view. A typed re-encode is never
// an edit; callers explicitly replace source bytes or use supported patches.
type Document struct {
	Definition Definition
	Data       []byte
	Path       string
	identity   os.FileInfo
}
type ProjectStore struct {
	dir  string
	base string
}

// A caller-selected repository root may be canonicalized before we append the
// owned .commandem/agents descendants; those descendants must not be links.
func OpenProject(repo string) *ProjectStore {
	if absolute, err := filepath.Abs(repo); err == nil {
		repo = absolute
	}
	if canonical, err := filepath.EvalSymlinks(repo); err == nil {
		repo = canonical
	}
	return &ProjectStore{dir: filepath.Join(repo, ".commandem", "agents"), base: repo}
}
func OpenProjectAt(dir string) *ProjectStore { return &ProjectStore{dir: dir} }
func (s *ProjectStore) Dir() string          { return s.dir }
func (s *ProjectStore) Base() string         { return s.base }
func definitionPath(dir, slug string) (string, error) {
	if !IsSlug(slug) {
		return "", fmt.Errorf("invalid agent slug %q", slug)
	}
	return filepath.Join(dir, slug+".toml"), nil
}

// resolvedPath locates slug's existing project-instance source in WHICHEVER
// of the three encodings it is actually stored in (section 1.1: a project
// instance may be TOML, YAML or JSON; TOML is only the library/template
// default). It is the multi-format counterpart of definitionPath, which
// stays TOML-only because it is also used to pick a path for a brand-new
// save before any source exists to resolve against. A missing source (no
// file, or no directory) is reported as the package's ErrNotFound so
// existing callers keep one not-found sentinel regardless of encoding; a
// slug present in two encodings (ResolveSource's "ambiguous" error) is
// propagated as-is rather than silently resolved to either one.
func (s *ProjectStore) resolvedPath(slug string) (string, Format, error) {
	if !IsSlug(slug) {
		return "", "", fmt.Errorf("invalid agent slug %q", slug)
	}
	path, format, err := ResolveSource(s.dir, slug)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", fmt.Errorf("%w: %s", ErrNotFound, slug)
		}
		return "", "", err
	}
	return path, format, nil
}

// readDocumentFormat is readDocument generalized over encoding. The TOML
// case delegates to the exact, unchanged readDocument/parseStoredTOML path
// (byte-identical behavior, including the ErrCorrupt-on-syntax-error and
// quarantine-eligible contract already relied on elsewhere). YAML and JSON
// are new: they share the same open/stat/read-with-identity-check discipline
// as readDocument, then decode via codec.go's Decode, which already applies
// the same strict-typing Validate() gate every encoding shares.
func readDocumentFormat(path string, format Format) (Document, error) {
	if format == FormatTOML {
		return readDocument(path)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Document{}, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(path))
	}
	if err != nil {
		return Document{}, err
	}
	if !info.Mode().IsRegular() {
		return Document{}, fmt.Errorf("agent definition must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return Document{}, err
	}
	opened, statErr := f.Stat()
	if statErr != nil || !os.SameFile(info, opened) {
		_ = f.Close()
		return Document{}, fmt.Errorf("agent source changed while opening")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return Document{}, err
	}
	def, err := Decode(data, format)
	doc := Document{Definition: def, Data: data, Path: path, identity: opened}
	if err != nil {
		return doc, err
	}
	return doc, nil
}

// formatExt returns the canonical file extension this package writes for a
// NEW definition in format. Loading tolerates both ".yaml" and ".yml"
// (DetectFormat), but a fresh save always picks ".yaml" so there is one
// predictable name for a format this package itself creates.
func formatExt(format Format) (string, error) {
	switch format {
	case FormatTOML:
		return ".toml", nil
	case FormatYAML:
		return ".yaml", nil
	case FormatJSON:
		return ".json", nil
	default:
		return "", fmt.Errorf("unsupported agent encoding %q", format)
	}
}

func formatPath(dir, slug string, format Format) (string, error) {
	if !IsSlug(slug) {
		return "", fmt.Errorf("invalid agent slug %q", slug)
	}
	ext, err := formatExt(format)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, slug+ext), nil
}

// refuseForeignFormat enforces section 1.1's "one definition, one file": it
// is the write-time guard alongside ResolveSource's read-time detection.
// Creating a NEW source in a different encoding than an already-existing one
// for the same slug would otherwise leave two files behind -- exactly the
// ambiguous pair ResolveSource refuses to pick between on the next read. A
// save in the SAME encoding as an existing source (an ordinary overwrite) is
// allowed through; a genuinely new slug is allowed through; an ALREADY
// ambiguous slug surfaces that error rather than being silently resolved.
func (s *ProjectStore) refuseForeignFormat(slug string, format Format) error {
	path, existing, err := ResolveSource(s.dir, slug)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if existing != format {
		return fmt.Errorf("agent %q already exists as %s (%s); use Convert to change its encoding, not a new %s source", slug, existing, path, format)
	}
	return nil
}

// LoadProject creates nothing. A corrupt committed source remains in place.
func (s *ProjectStore) LoadProject(slug string) (Document, error) {
	if err := validateDirectoryPath(s.dir); err != nil {
		return Document{}, err
	}
	path, format, err := s.resolvedPath(slug)
	if err != nil {
		return Document{}, err
	}
	doc, err := readDocumentFormat(path, format)
	if err != nil {
		return Document{}, err
	}
	if doc.Definition.Slug != slug {
		return Document{}, fmt.Errorf("stored slug %q does not match %q", doc.Definition.Slug, slug)
	}
	return doc, nil
}

// SaveProject explicitly replaces source bytes after typed validation and a
// fresh on-disk version-ceiling check under a required cross-process lock.
func (s *ProjectStore) SaveProject(slug string, data []byte) error {
	data = bytes.Clone(data)
	path, err := definitionPath(s.dir, slug)
	if err != nil {
		return err
	}
	def, err := parseStoredTOML(data)
	if err != nil {
		return err
	}
	if def.Slug != slug {
		return fmt.Errorf("agent slug %q does not match save slug %q", def.Slug, slug)
	}
	if err := writableVersion(def); err != nil {
		return err
	}
	if err := prepareDir(s.dir, path); err != nil {
		return err
	}
	unlock, err := strictRecordLock(path)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := readDocument(path)
	if err == nil {
		if err := writableVersion(current.Definition); err != nil {
			return err
		}
		if bytes.Equal(current.Data, data) {
			return nil
		}
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	return writeOwnedAtomic(path, data)
}

// SaveProjectFormat is SaveProject generalized to the format a NEW
// definition picks (section 1.1: "only a new definition picks a format").
// SaveProject itself stays the TOML-only legacy path (byte-identical, so
// every existing TOML caller and test is unaffected); the TOML case here
// delegates straight to it after the same one-file-per-slug guard the
// YAML/JSON cases apply, so there is exactly one write path per encoding.
func (s *ProjectStore) SaveProjectFormat(slug string, data []byte, format Format) error {
	data = bytes.Clone(data)
	if format == FormatTOML {
		if err := s.refuseForeignFormat(slug, format); err != nil {
			return err
		}
		return s.SaveProject(slug, data)
	}
	// Resolve the ACTUAL existing path first, same reasoning as PatchProject:
	// an existing YAML source may be "<slug>.yml", not this package's own
	// ".yaml" save convention. Overwriting it must target that real file, not
	// a freshly computed ".yaml" path that would create an ambiguous sibling
	// alongside it. Only a genuinely new slug picks formatPath's canonical
	// extension.
	path, existing, err := ResolveSource(s.dir, slug)
	switch {
	case err == nil:
		if existing != format {
			return fmt.Errorf("agent %q already exists as %s (%s); use Convert to change its encoding, not a new %s source", slug, existing, path, format)
		}
	case errors.Is(err, os.ErrNotExist):
		path, err = formatPath(s.dir, slug, format)
		if err != nil {
			return err
		}
	default:
		return err // ambiguous slug, or a directory read failure
	}
	def, err := Decode(data, format)
	if err != nil {
		return err
	}
	if def.Slug != slug {
		return fmt.Errorf("agent slug %q does not match save slug %q", def.Slug, slug)
	}
	if err := writableVersion(def); err != nil {
		return err
	}
	if err := prepareDir(s.dir, path); err != nil {
		return err
	}
	unlock, err := strictRecordLock(path)
	if err != nil {
		return err
	}
	defer unlock()
	current, err := readDocumentFormat(path, format)
	if err == nil {
		if err := writableVersion(current.Definition); err != nil {
			return err
		}
		if bytes.Equal(current.Data, data) {
			return nil
		}
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	return writeOwnedAtomic(path, data)
}

// ScalarPatch supports root strings and simple model/routing/permission/
// provenance fields. Structural, multiline and hash-bearing bindings require F2's
// source-preserving format editor and are refused rather than reserialized.
type ScalarPatch map[string]any

var patchKinds = map[string]reflect.Kind{
	"name": reflect.String, "description": reflect.String, "system": reflect.String,
	"model.id": reflect.String, "model.effort": reflect.String, "model.speed": reflect.String, "model.inference_geo": reflect.String,
	"routing.role": reflect.String, "routing.engine": reflect.String, "routing.account": reflect.String,
	"permissions.mode": reflect.String, "permissions.policy": reflect.String, "permissions.allow_web": reflect.Bool,
	"provenance.imported_from": reflect.String, "provenance.source_sha256": reflect.String,
	// Agent Builder editor (Mission m-ad137ec2, round 2). Still scalar-shaped
	// bindings the format-preserving editors can rewrite in place: the team
	// role, the outcome/schedule properties (their parent tables are created
	// when absent) and the capability allowlist (a flat []string).
	"persona.role":            reflect.String,
	"properties.outcome.goal": reflect.String, "properties.outcome.gate": reflect.String,
	"properties.schedule.cron": reflect.String, "properties.schedule.mode": reflect.String,
	"tools.allow": reflect.Slice,
}

// PatchValueOK reports whether value is a well-typed value for key (see patchValueOK).
func PatchValueOK(key string, value any) bool { return patchValueOK(key, value) }

// patchValueOK reports whether value is a well-typed value for key: the kind
// the key declares, and for a slice key, a []string.
func patchValueOK(key string, value any) bool {
	kind, ok := patchKinds[key]
	if !ok || value == nil || reflect.TypeOf(value).Kind() != kind {
		return false
	}
	if kind == reflect.Slice {
		_, isStrings := value.([]string)
		return isStrings
	}
	return true
}

// EditableKey reports whether key is a dotted field PatchProject can edit.
func EditableKey(key string) bool { _, ok := patchKinds[key]; return ok }

// genericPatchValue converts a patch value to the shape the generic decoders
// (TOML, YAML, JSON) produce, so the "only the requested paths moved" guard
// compares like with like.
func genericPatchValue(value any) any {
	if list, ok := value.([]string); ok {
		out := make([]any, len(list))
		for i, v := range list {
			out[i] = v
		}
		return out
	}
	return value
}

// PatchProject applies patch in whatever encoding slug's source currently
// uses, never converting it (F2: "store edits write back in the source
// encoding"). TOML keeps the exact pre-F2 tomledit-based editor below,
// unchanged; YAML and JSON dispatch to the node-API / generic-object editors
// in edit.go. A slug with no source yet, or an ambiguous (two-format) one,
// is handled by resolving against TOML's own definitionPath: the TOML path
// below already produces the correct ErrNotFound (via its LoadProject call,
// now format-aware) and correctly surfaces ResolveSource's ambiguous error,
// so there is no separate not-found/ambiguous handling to duplicate here.
func (s *ProjectStore) PatchProject(slug string, patch ScalarPatch) error {
	_, _, err := s.patchProject(slug, patch, false)
	return err
}

// PatchPreview applies patch in memory only and reports what a real
// PatchProject would do: the validated result definition and whether the
// source bytes would change. It writes nothing. Every refusal PatchProject
// raises (unsupported key or source form, a result that fails validation) is
// raised identically here, which is what lets an editor validate an unsaved
// draft through the SAME code path that will save it.
func (s *ProjectStore) PatchPreview(slug string, patch ScalarPatch) (Definition, bool, error) {
	return s.patchProject(slug, patch, true)
}

func (s *ProjectStore) patchProject(slug string, patch ScalarPatch, dry bool) (Definition, bool, error) {
	if !IsSlug(slug) {
		return Definition{}, false, fmt.Errorf("invalid agent slug %q", slug)
	}
	// The ACTUAL resolved path is used below, not a recomputed formatPath:
	// a YAML source may be named "<slug>.yml" rather than this package's own
	// ".yaml" save convention (DetectFormat accepts both), and recomputing
	// the path from the format alone would silently target the wrong file.
	path, format, err := ResolveSource(s.dir, slug)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Definition{}, false, err // ambiguous slug, or a directory read failure
	}
	if err == nil && format != FormatTOML {
		return s.patchProjectStructured(slug, path, format, patch, dry)
	}
	return s.patchProjectTOML(slug, patch, dry)
}

func (s *ProjectStore) patchProjectTOML(slug string, patch ScalarPatch, dry bool) (Definition, bool, error) {
	path, err := definitionPath(s.dir, slug)
	if err != nil {
		return Definition{}, false, err
	}
	for key, value := range patch {
		if !patchValueOK(key, value) {
			return Definition{}, false, fmt.Errorf("%w: unsupported scalar patch %q", ErrUnsupportedEdit, key)
		}
	}
	if err := support.GuardTestWrite(path); err != nil {
		return Definition{}, false, err
	}
	// Missing-source edits must not create a lock file or directory.
	if _, err := s.LoadProject(slug); err != nil {
		return Definition{}, false, err
	}
	unlock, err := strictRecordLock(path)
	if err != nil {
		return Definition{}, false, err
	}
	defer unlock()
	doc, err := readDocument(path)
	if err != nil {
		return Definition{}, false, err
	}
	if err := writableVersion(doc.Definition); err != nil {
		return Definition{}, false, err
	}
	if len(patch) == 0 {
		return doc.Definition, false, nil
	}
	if bytes.Contains(doc.Data, []byte{34, 34, 34}) || bytes.Contains(doc.Data, []byte{39, 39, 39}) {
		return Definition{}, false, fmt.Errorf("%w: multiline TOML requires the format editor", ErrUnsupportedEdit)
	}
	before := map[string]any{}
	if _, err := toml.Decode(string(doc.Data), &before); err != nil {
		return Definition{}, false, err
	}
	expected := cloneTOMLMap(before)
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := strings.Split(string(doc.Data), "\n")
	for _, key := range keys {
		parts := strings.Split(key, ".")
		section, leaf := strings.Join(parts[:len(parts)-1], "."), parts[len(parts)-1]
		if commentSensitiveBinding(lines, parts) {
			return Definition{}, false, fmt.Errorf("%w: targeted comment or hash-bearing binding requires the format editor", ErrUnsupportedEdit)
		}
		value := reflect.ValueOf(patch[key])
		var encoded string
		switch {
		case value.Kind() == reflect.String:
			encoded = tomledit.EncString(value.String())
			setMapValue(expected, parts, value.String())
		case value.Kind() == reflect.Slice:
			list, _ := patch[key].([]string)
			items := make([]string, len(list))
			for i, item := range list {
				items[i] = tomledit.EncString(item)
			}
			encoded = "[" + strings.Join(items, ", ") + "]"
			setMapValue(expected, parts, genericPatchValue(list))
		default:
			encoded = strconv.FormatBool(value.Bool())
			setMapValue(expected, parts, value.Bool())
		}
		if len(parts) == 1 {
			lines = tomledit.SetKey(lines, key, encoded)
		} else {
			lines = tomledit.SetKeyInSection(lines, section, leaf, encoded, "")
		}
	}
	data := []byte(strings.Join(lines, "\n"))
	def, err := parseStoredTOML(data)
	if err != nil {
		return Definition{}, false, fmt.Errorf("%w: scalar patch cannot preserve this source form: %v", ErrUnsupportedEdit, err)
	}
	after := map[string]any{}
	if _, err := toml.Decode(string(data), &after); err != nil {
		return Definition{}, false, err
	}
	if !reflect.DeepEqual(expected, after) || def.Slug != slug {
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

// The existing scalar helpers do not retain binding inline comments. Refuse
// a target line containing a hash, including a quoted hash we do not lex here,
// while allowing unrelated leading comments to remain byte-identical.
func commentSensitiveBinding(lines []string, parts []string) bool {
	start, end := 0, tomledit.Bound(lines)
	key := parts[0]
	if len(parts) > 1 {
		var found bool
		start, end, found = tomledit.SectionBounds(lines, strings.Join(parts[:len(parts)-1], "."), "")
		if !found {
			return false
		}
		key = parts[len(parts)-1]
	}
	for _, line := range lines[start:end] {
		binding := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if strings.HasPrefix(binding, key) && strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(binding, key)), "=") && strings.Contains(line, "#") {
			return true
		}
	}
	return false
}
func cloneTOMLMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src))
	for key, value := range src {
		if child, ok := value.(map[string]any); ok {
			out[key] = cloneTOMLMap(child)
		} else {
			out[key] = value
		}
	}
	return out
}
func setMapValue(m map[string]any, parts []string, value any) {
	if len(parts) == 1 {
		m[parts[0]] = value
		return
	}
	child, ok := m[parts[0]].(map[string]any)
	if !ok {
		child = map[string]any{}
		m[parts[0]] = child
	}
	setMapValue(child, parts[1:], value)
}
func writableVersion(def Definition) error {
	if def.Version > CurrentVersion {
		return fmt.Errorf("%w: v%d > v%d; refusing to rewrite; update commandem", ErrNewerSchema, def.Version, CurrentVersion)
	}
	return nil
}
func prepareDir(dir, path string) error {
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	if err := validateDirectoryPath(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create agent directory: %w", err)
	}
	if err := validateDirectoryPath(dir); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("agent store must be a regular directory")
	}
	return nil
}

// ensureLockIgnore drops a one-line .gitignore beside the definitions the
// first time a lock is taken. Lock files must stay on disk (removing one
// while another process waits on it would break mutual exclusion), so they
// are hidden from git instead of left as untracked noise. Best effort and
// never overwrites an existing file; the lock itself does not depend on it.
func ensureLockIgnore(dir string) {
	path := filepath.Join(dir, ".gitignore")
	if support.GuardTestWrite(path) != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString("# Commandem agent store lock files (not part of any definition)\n*.lck\n")
	_ = f.Close()
}

func strictRecordLock(path string) (func(), error) {
	lockPath := path + ".lck"
	if err := validateDirectoryPath(filepath.Dir(path)); err != nil {
		return nil, err
	}
	initial, err := os.Lstat(lockPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil && !initial.Mode().IsRegular() {
		return nil, fmt.Errorf("agent lock must be a regular file")
	}
	ensureLockIgnore(filepath.Dir(path))
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open agent lock: %w", err)
	}
	opened, statErr := f.Stat()
	current, pathErr := os.Lstat(lockPath)
	if statErr != nil || pathErr != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, current) || (initial != nil && !os.SameFile(initial, opened)) {
		_ = f.Close()
		return nil, fmt.Errorf("agent lock identity changed while opening")
	}
	return holdVerifiedFileLock(f, lockPath, opened, false, filelock.Lock)
}

// Acquiring a blocking advisory lock may wait while its name is replaced.
// Revalidate after acquisition before any protected read or mutation. The
// injectable acquisition function is an internal deterministic test seam.
func holdVerifiedFileLock(f *os.File, path string, opened os.FileInfo, directory bool, acquire func(*os.File) error) (func(), error) {
	if err := acquire(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("acquire agent store lock: %w", err)
	}
	current, err := os.Lstat(path)
	regular := err == nil && current.Mode().IsRegular()
	if directory {
		regular = err == nil && current.IsDir() && current.Mode()&os.ModeSymlink == 0
	}
	if err != nil || !regular || !os.SameFile(opened, current) {
		_ = filelock.Unlock(f)
		_ = f.Close()
		return nil, fmt.Errorf("agent lock identity changed or is unresolved after acquisition")
	}
	return func() { _ = filelock.Unlock(f); _ = f.Close() }, nil
}

// Existing path components are directories, never store-owned symlinks. The
// two documented macOS system aliases are normalized before this check, so a
// normal /tmp or /var/folders test root is not mistaken for an agent link.
func validateDirectoryPath(dir string) error {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		for _, alias := range []string{"/tmp", "/var"} {
			if absolute == alias || strings.HasPrefix(absolute, alias+"/") {
				absolute = "/private" + absolute
				break
			}
		}
	}
	volume := filepath.VolumeName(absolute)
	current := volume + string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(absolute, current), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("agent store path component %q must be a regular directory", part)
		}
	}
	return nil
}

// A fresh exclusive temporary file prevents predictable sidecar links from
// truncating another file. Cleanup touches only the inode this call created.
func writeOwnedAtomic(path string, data []byte) error {
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := validateDirectoryPath(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".agentdef-*")
	if err != nil {
		return err
	}
	temporary := f.Name()
	owned, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		return statErr
	}
	cleanup := func() error {
		current, err := os.Lstat(temporary)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !os.SameFile(owned, current) {
			return fmt.Errorf("agent temporary identity changed; retained unresolved entry")
		}
		return os.Remove(temporary)
	}
	written, writeErr := f.Write(data)
	if writeErr == nil && written != len(data) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(err, cleanup())
	}
	current, err := os.Lstat(temporary)
	if err != nil || !os.SameFile(owned, current) {
		return errors.Join(fmt.Errorf("agent temporary identity changed before publication"), cleanup())
	}
	if err := validateDirectoryPath(dir); err != nil {
		return errors.Join(err, cleanup())
	}
	if err := os.Rename(temporary, path); err != nil {
		return errors.Join(err, cleanup())
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr = d.Close()
	return errors.Join(syncErr, closeErr)
}
func readDocument(path string) (Document, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Document{}, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(path))
	}
	if err != nil {
		return Document{}, err
	}
	if !info.Mode().IsRegular() {
		return Document{}, fmt.Errorf("agent definition must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return Document{}, err
	}
	opened, statErr := f.Stat()
	if statErr != nil || !os.SameFile(info, opened) {
		_ = f.Close()
		return Document{}, fmt.Errorf("agent source changed while opening")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return Document{}, err
	}
	def, err := parseStoredTOML(data)
	doc := Document{Definition: def, Data: data, Path: path, identity: opened}
	if err != nil {
		return doc, err
	}
	return doc, nil
}
func parseStoredTOML(data []byte) (Definition, error) {
	if len(data) > MaxFileBytes {
		return Definition{}, fmt.Errorf("agent definition exceeds %d bytes", MaxFileBytes)
	}
	var generic map[string]any
	if _, err := toml.Decode(string(data), &generic); err != nil {
		return Definition{}, fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	var def Definition
	if _, err := toml.Decode(string(data), &def); err != nil {
		return Definition{}, fmt.Errorf("unsupported agent field type: %w", err)
	}
	if err := Validate(def); err != nil {
		return Definition{}, err
	}
	if def.Metadata != nil {
		if err := normalizeNumbers(&def.Metadata); err != nil {
			return Definition{}, err
		}
	}
	if def.Tools.Custom != nil {
		if err := normalizeNumbers(&def.Tools.Custom); err != nil {
			return Definition{}, err
		}
	}
	return def, nil
}
func normalizeNumbers(value any) error {
	target := reflect.ValueOf(value)
	if target.Kind() != reflect.Pointer || target.IsNil() {
		return fmt.Errorf("agent JSON normalization requires a nonnil target pointer")
	}
	admitted, err := admitNativeJSONValue(target.Elem().Interface(), 0)
	if err != nil {
		return err
	}
	data, err := json.Marshal(admitted)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(value)
}

// The TOML decoder may produce native date/time structs. Marshaling those
// would silently turn them into strings or objects, so only JSON-compatible
// scalar/map/slice values are admitted. The copy also canonicalizes native
// negative zero to zero, matching F1 without changing the source document.
func admitNativeJSONValue(value any, depth int) (any, error) {
	if depth > 64 {
		return nil, fmt.Errorf("agent JSON-compatible value nesting exceeds 64")
	}
	if value == nil {
		return nil, nil
	}
	if number, ok := value.(json.Number); ok {
		return number, nil
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Map:
		if v.IsNil() {
			return nil, nil
		}
		if v.Type().Key().Kind() != reflect.String {
			return nil, fmt.Errorf("agent JSON object keys must be strings")
		}
		out := make(map[string]any, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			admitted, err := admitNativeJSONValue(iter.Value().Interface(), depth+1)
			if err != nil {
				return nil, err
			}
			out[iter.Key().String()] = admitted
		}
		return out, nil
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return nil, nil
		}
		out := make([]any, v.Len())
		for i := range out {
			admitted, err := admitNativeJSONValue(v.Index(i).Interface(), depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = admitted
		}
		return out, nil
	case reflect.String:
		return v.String(), nil
	case reflect.Bool:
		return v.Bool(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint(), nil
	case reflect.Float32, reflect.Float64:
		number := v.Float()
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, fmt.Errorf("agent JSON numbers must be finite")
		}
		if number == 0 {
			number = 0
		}
		if v.Kind() == reflect.Float32 {
			return float32(number), nil
		}
		return number, nil
	default:
		return nil, fmt.Errorf("TOML value type %T has no JSON-compatible representation", value)
	}
}

type LibraryVersion struct {
	Slug    string
	Version int
	SHA256  string
}
type LibraryStore struct{ dir string }

func OpenLibrary() *LibraryStore             { return OpenLibraryAt(support.Path("agent_defs")) }
func OpenLibraryAt(dir string) *LibraryStore { return &LibraryStore{dir: dir} }
func (s *LibraryStore) Dir() string          { return s.dir }

var versionPattern = regexp.MustCompile(`^v([1-9][0-9]*)\.toml(\.corrupt)?$`)

func (s *LibraryStore) directory(slug string) (string, error) {
	if !IsSlug(slug) {
		return "", fmt.Errorf("invalid agent slug %q", slug)
	}
	dir := filepath.Join(s.dir, slug)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("agent library entry must be a regular directory")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return dir, nil
}
func (s *LibraryStore) lock() (func(), error) {
	if err := validateDirectoryPath(s.dir); err != nil {
		return nil, err
	}
	initial, err := os.Lstat(s.dir)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(s.dir)
	if err != nil {
		return nil, err
	}
	opened, statErr := f.Stat()
	current, pathErr := os.Lstat(s.dir)
	if statErr != nil || pathErr != nil || !opened.IsDir() || !os.SameFile(initial, opened) || !os.SameFile(opened, current) {
		_ = f.Close()
		return nil, fmt.Errorf("agent library directory identity changed while opening")
	}
	return holdVerifiedFileLock(f, s.dir, opened, true, filelock.Lock)
}
func libraryNumbers(dir string, includeCorrupt bool) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var nums []int
	for _, entry := range entries {
		match := versionPattern.FindStringSubmatch(entry.Name())
		if match == nil || (!includeCorrupt && match[2] != "") {
			continue
		}
		n, err := strconv.Atoi(match[1])
		if err != nil {
			return nil, err
		}
		nums = append(nums, n)
	}
	sort.Ints(nums)
	return nums, nil
}

// SaveLibrary preserves exact bytes in a new immutable version. Quarantined
// slots participate in numbering, so corruption never permits revision reuse.
func (s *LibraryStore) SaveLibrary(slug string, data []byte) (LibraryVersion, error) {
	data = bytes.Clone(data)
	dir, err := s.directory(slug)
	if err != nil {
		return LibraryVersion{}, err
	}
	def, err := parseStoredTOML(data)
	if err != nil {
		return LibraryVersion{}, err
	}
	if def.Slug != slug {
		return LibraryVersion{}, fmt.Errorf("agent slug does not match library name")
	}
	if err := writableVersion(def); err != nil {
		return LibraryVersion{}, err
	}
	if err := prepareDir(s.dir, dir); err != nil {
		return LibraryVersion{}, err
	}
	unlock, err := s.lock()
	if err != nil {
		return LibraryVersion{}, err
	}
	defer unlock()
	if _, err := s.directory(slug); err != nil {
		return LibraryVersion{}, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return LibraryVersion{}, err
	}
	nums, err := libraryNumbers(dir, true)
	if err != nil {
		return LibraryVersion{}, err
	}
	n := 1
	if len(nums) != 0 {
		n = nums[len(nums)-1] + 1
	}
	for attempts := 0; attempts < 1024; attempts++ {
		if n < 1 {
			return LibraryVersion{}, fmt.Errorf("agent library versions exhausted")
		}
		path := filepath.Join(dir, fmt.Sprintf("v%d.toml", n))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			n++
			continue
		}
		if err != nil {
			return LibraryVersion{}, err
		}
		written, writeErr := f.Write(data)
		if writeErr == nil && written != len(data) {
			writeErr = io.ErrShortWrite
		}
		if writeErr == nil {
			writeErr = f.Sync()
		}
		closeErr := f.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			return LibraryVersion{}, err
		}
		d, err := os.Open(dir)
		if err != nil {
			return LibraryVersion{}, err
		}
		syncErr := d.Sync()
		closeErr = d.Close()
		if err := errors.Join(syncErr, closeErr); err != nil {
			return LibraryVersion{}, err
		}
		return LibraryVersion{Slug: slug, Version: n, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}, nil
	}
	return LibraryVersion{}, fmt.Errorf("agent library save exceeded reservation attempts")
}
func (s *LibraryStore) LoadLibrary(slug string, version int) (Document, LibraryVersion, error) {
	dir, err := s.directory(slug)
	if err != nil {
		return Document{}, LibraryVersion{}, err
	}
	if version < 0 {
		return Document{}, LibraryVersion{}, fmt.Errorf("agent library version cannot be negative")
	}
	unlock, err := s.lock()
	if errors.Is(err, os.ErrNotExist) {
		return Document{}, LibraryVersion{}, ErrNotFound
	}
	if err != nil {
		return Document{}, LibraryVersion{}, err
	}
	defer unlock()
	if version == 0 {
		nums, err := libraryNumbers(dir, false)
		if err != nil {
			return Document{}, LibraryVersion{}, err
		}
		if len(nums) == 0 {
			return Document{}, LibraryVersion{}, ErrNotFound
		}
		version = nums[len(nums)-1]
	}
	path := filepath.Join(dir, fmt.Sprintf("v%d.toml", version))
	doc, err := readDocument(path)
	if err != nil {
		// Syntax corruption alone is quarantined; unsupported newer fields remain.
		if errors.Is(err, ErrCorrupt) {
			if quarantineErr := quarantineSampled(doc); quarantineErr != nil {
				return Document{}, LibraryVersion{}, errors.Join(err, quarantineErr)
			}
		}
		return Document{}, LibraryVersion{}, err
	}
	if doc.Definition.Slug != slug {
		return Document{}, LibraryVersion{}, fmt.Errorf("stored library slug does not match %q", slug)
	}
	return doc, LibraryVersion{Slug: slug, Version: version, SHA256: fmt.Sprintf("%x", sha256.Sum256(doc.Data))}, nil
}

// Quarantine only the sampled regular source, preserving an existing
// destination. Identity/content uncertainty retains the source unresolved.
func quarantineSampled(doc Document) error {
	if doc.identity == nil {
		return fmt.Errorf("corrupt source identity unresolved")
	}
	if err := support.GuardTestWrite(doc.Path); err != nil {
		return err
	}
	if err := validateDirectoryPath(filepath.Dir(doc.Path)); err != nil {
		return err
	}
	current, err := os.Lstat(doc.Path)
	if err != nil || !os.SameFile(doc.identity, current) {
		return fmt.Errorf("corrupt source identity changed; retained unresolved source")
	}
	sampled, sampleErr := readDocument(doc.Path)
	if (sampleErr != nil && !errors.Is(sampleErr, ErrCorrupt)) || sampled.identity == nil || !os.SameFile(doc.identity, sampled.identity) || !bytes.Equal(sampled.Data, doc.Data) {
		return fmt.Errorf("corrupt source content changed; retained unresolved source")
	}
	quarantine := doc.Path + ".corrupt"
	if err := os.Link(doc.Path, quarantine); err != nil {
		return fmt.Errorf("preserve corrupt source without replacing quarantine: %w", err)
	}
	linked, linkErr := os.Lstat(quarantine)
	current, pathErr := os.Lstat(doc.Path)
	if linkErr != nil || pathErr != nil || !os.SameFile(doc.identity, linked) || !os.SameFile(doc.identity, current) {
		return fmt.Errorf("corrupt source identity changed after linking; both entries retained")
	}
	if err := os.Remove(doc.Path); err != nil {
		return err
	}
	return nil
}

// TemplateStore provides a read-only boundary. T1 owns embedded payloads.
type TemplateStore struct{ fs fs.FS }

func OpenTemplates(fsys fs.FS) *TemplateStore { return &TemplateStore{fs: fsys} }
func (s *TemplateStore) LoadTemplate(slug string) (Document, error) {
	if !IsSlug(slug) {
		return Document{}, fmt.Errorf("invalid template slug %q", slug)
	}
	if s.fs == nil {
		return Document{}, fmt.Errorf("agent template filesystem is nil")
	}
	path := slug + ".toml"
	f, err := s.fs.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Document{}, ErrNotFound
	}
	if err != nil {
		return Document{}, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return Document{}, err
	}
	def, err := parseStoredTOML(data)
	if err != nil {
		return Document{}, err
	}
	if def.Slug != slug {
		return Document{}, fmt.Errorf("template slug does not match %q", slug)
	}
	return Document{Definition: def, Data: data, Path: path}, nil
}
func (s *TemplateStore) ListTemplates() ([]string, error) {
	if s.fs == nil {
		return nil, fmt.Errorf("agent template filesystem is nil")
	}
	entries, err := fs.ReadDir(s.fs, ".")
	if err != nil {
		return nil, err
	}
	var slugs []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".toml") {
			continue
		}
		slug := strings.TrimSuffix(entry.Name(), ".toml")
		if !IsSlug(slug) {
			continue
		}
		if _, err := s.LoadTemplate(slug); err != nil {
			return nil, err
		}
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	return slugs, nil
}
