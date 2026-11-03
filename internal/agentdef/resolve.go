package agentdef

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/BurntSushi/toml"
	"path/filepath"
	"regexp"
	"strconv"
)

// RefSource names where a definition reference resolves from.
type RefSource string

const (
	RefProject RefSource = "project"
	RefLibrary RefSource = "library"
)

// Ref is a parsed definition reference. Version 0 means a project definition
// or an unpinned (latest) library definition.
type Ref struct {
	Source  RefSource
	Slug    string
	Version int
}

var refPattern = regexp.MustCompile(`^(project|library):([a-z0-9-]+)(?:@([1-9][0-9]*))?$`)

// ParseRef parses ^(project|library):[a-z0-9-]+(@[1-9][0-9]*)?$ and also
// applies the store's slug rules. A version on a project ref is refused.
func ParseRef(s string) (Ref, error) {
	m := refPattern.FindStringSubmatch(s)
	if m == nil {
		return Ref{}, fmt.Errorf("invalid definition ref %q: want project:<slug> or library:<slug>[@<version>]", s)
	}
	r := Ref{Source: RefSource(m[1]), Slug: m[2]}
	if !IsSlug(r.Slug) {
		return Ref{}, fmt.Errorf("invalid definition ref %q: invalid slug", s)
	}
	if m[3] != "" {
		if r.Source == RefProject {
			return Ref{}, fmt.Errorf("invalid definition ref %q: project definitions cannot be version-pinned", s)
		}
		n, err := strconv.Atoi(m[3])
		if err != nil || n < 1 {
			return Ref{}, fmt.Errorf("invalid definition ref %q: bad version", s)
		}
		r.Version = n
	}
	return r, nil
}

func (r Ref) String() string {
	if r.Version > 0 {
		return fmt.Sprintf("%s:%s@%d", r.Source, r.Slug, r.Version)
	}
	return fmt.Sprintf("%s:%s", r.Source, r.Slug)
}

// ErrQuarantinedNewer marks the one self-authored library error whose text may
// pass through the sanitizer. Classification is by identity, never by text.
var ErrQuarantinedNewer = errors.New("newer quarantined library version")

// DefinitionPin records exactly which bytes a reference resolved to.
type DefinitionPin struct {
	Ref            string `json:"ref"`
	Source         string `json:"source"`
	LibraryVersion int    `json:"library_version,omitempty"`
	SHA256         string `json:"sha256"`
	SchemaVersion  int    `json:"schema_version"`
}

// Snapshot is a resolved definition with its exact source bytes and pin.
type Snapshot struct {
	Definition *Definition
	Data       []byte
	Pin        DefinitionPin
}

// LoadProjectReadOnly reads a project definition through the store's path
// hardening. It never creates, quarantines or rewrites anything. A newer
// schema is returned as read; ResolveReadOnly refuses it.
func LoadProjectReadOnly(workingDir, slug string) (*Definition, []byte, error) {
	doc, err := OpenProject(workingDir).LoadProject(slug)
	if err != nil {
		return nil, nil, err
	}
	def := doc.Definition
	return &def, doc.Data, nil
}

// LoadLibraryReadOnly reads a library version (0 = latest). Unlike
// LibraryStore.LoadLibrary it takes no lock, creates nothing and never
// renames a corrupt version to .corrupt. Versions are immutable O_EXCL files.
func LoadLibraryReadOnly(slug string, version int) (*Definition, []byte, int, error) {
	if version < 0 {
		return nil, nil, 0, fmt.Errorf("agent library version cannot be negative")
	}
	s := OpenLibrary()
	if err := validateDirectoryPath(s.Dir()); err != nil {
		return nil, nil, 0, err
	}
	dir, err := s.directory(slug)
	if err != nil {
		return nil, nil, 0, err
	}
	if version == 0 {
		nums, err := libraryNumbers(dir, false)
		if err != nil {
			return nil, nil, 0, err
		}
		all, err := libraryNumbers(dir, true)
		if err != nil {
			return nil, nil, 0, err
		}
		if len(all) > 0 && (len(nums) == 0 || all[len(all)-1] > nums[len(nums)-1]) {
			newest := all[len(all)-1]
			hint := "repair or remove the quarantined file"
			if len(nums) > 0 {
				hint = fmt.Sprintf("pin the readable version explicitly with library:%s@%d, or repair the quarantined file", slug, nums[len(nums)-1])
			}
			return nil, nil, 0, fmt.Errorf("%w: %w: library %s version v%d is quarantined (v%d.toml.corrupt) and newer than any readable version; %s", ErrCorrupt, ErrQuarantinedNewer, slug, newest, newest, hint)
		}
		if len(nums) == 0 {
			return nil, nil, 0, fmt.Errorf("%w: %s", ErrNotFound, slug)
		}
		version = nums[len(nums)-1]
	}
	doc, err := readDocument(filepath.Join(dir, fmt.Sprintf("v%d.toml", version)))
	if err != nil {
		return nil, nil, 0, err
	}
	if doc.Definition.Slug != slug {
		return nil, nil, 0, fmt.Errorf("stored library slug does not match %q", slug)
	}
	def := doc.Definition
	return &def, doc.Data, version, nil
}

// ResolveReadOnly resolves ref without mutating anything: no .corrupt, no
// mkdir, no lock files. A definition on a newer schema than this binary is
// refused with ErrNewerSchema.
func ResolveReadOnly(ref Ref, workingDir string) (Snapshot, error) {
	var (
		def     *Definition
		data    []byte
		libVers int
		err     error
	)
	switch ref.Source {
	case RefProject:
		if ref.Version != 0 {
			return Snapshot{}, fmt.Errorf("project definitions cannot be version-pinned: %s", ref)
		}
		def, data, err = LoadProjectReadOnly(workingDir, ref.Slug)
	case RefLibrary:
		def, data, libVers, err = LoadLibraryReadOnly(ref.Slug, ref.Version)
	default:
		return Snapshot{}, fmt.Errorf("unknown definition source %q", ref.Source)
	}
	if err != nil {
		return Snapshot{}, sanitizeLoadError(ref, workingDir, err)
	}
	if def.Version > CurrentVersion {
		return Snapshot{}, fmt.Errorf("%w: %s is v%d, this build supports v%d", ErrNewerSchema, ref, def.Version, CurrentVersion)
	}
	return Snapshot{Definition: def, Data: data, Pin: DefinitionPin{
		Ref:            ref.String(),
		Source:         string(ref.Source),
		LibraryVersion: libVers,
		SHA256:         fmt.Sprintf("%x", sha256.Sum256(data)),
		SchemaVersion:  def.Version,
	}}, nil
}

// sanitizeLoadError keeps a load failure classifiable (errors.Is still sees
// ErrCorrupt, ErrNotFound, ErrNewerSchema) but never echoes file content: a
// parser's quoted fragment of a definition could carry a secret. Parse
// errors report the file and line only; other failures report the ref and
// point at `agents --validate` for detail.
func sanitizeLoadError(ref Ref, workingDir string, err error) error {
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrNewerSchema) || errors.Is(err, ErrQuarantinedNewer) {
		return err
	}
	var perr toml.ParseError
	if errors.As(err, &perr) {
		path := "definition " + ref.String()
		if ref.Source == RefProject {
			path = filepath.Join(OpenProject(workingDir).Dir(), ref.Slug+".toml")
		} else if dir, derr := OpenLibrary().directory(ref.Slug); derr == nil {
			v := ref.Version
			if v == 0 {
				if nums, _ := libraryNumbers(dir, false); len(nums) > 0 {
					v = nums[len(nums)-1]
				}
			}
			path = filepath.Join(dir, fmt.Sprintf("v%d.toml", v))
		}
		return fmt.Errorf("%w: %s: TOML syntax error at line %d (content withheld)", ErrCorrupt, path, perr.Position.Line)
	}
	if errors.Is(err, ErrCorrupt) {
		return fmt.Errorf("%w: definition %s is not valid TOML (content withheld)", ErrCorrupt, ref)
	}
	return fmt.Errorf("definition %s could not be loaded or is invalid (details withheld; run `commandem agents <project> --validate %s` for the validator's report)", ref, ref.Slug)
}
