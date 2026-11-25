package swarmtemplate

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type Version struct {
	Name     string    `json:"name"`
	Version  int       `json:"version"`
	Revision string    `json:"revision"`
	SavedAt  time.Time `json:"saved_at"`
}

func (v Version) Ref() swarm.TemplateRef {
	return swarm.TemplateRef{Name: v.Name, Version: v.Version, Revision: v.Revision}
}

// VersionProblem preserves the identity and cause of an unreadable version.
type VersionProblem struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Error   string `json:"error"`
}

type Summary struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Latest      Version          `json:"latest"`
	Problems    []VersionProblem `json:"problems,omitempty"`
	// Builtin marks a template shipped with the binary; ShadowsBuiltin marks a
	// user template whose name hides a built-in. Both additive.
	Builtin        bool `json:"builtin,omitempty"`
	ShadowsBuiltin bool `json:"shadows_builtin,omitempty"`
}

type Store struct{ dir string }

// Opening a store is read-only; directories are created only by Save.
func Open() *Store             { return OpenAt(support.Path("swarm_templates")) }
func OpenAt(dir string) *Store { return &Store{dir: dir} }
func (s *Store) Dir() string   { return s.dir }

var versionRE = regexp.MustCompile(`^v([1-9][0-9]*)\.toml(\.corrupt)?$`)

// Lock the directory itself so readers create no lock files. Readers must
// wait for exclusive-create writes to finish before parsing or quarantining
// a version. Lock failures are errors, never permission to read a partial file.
func (s *Store) lock() (func(), error) {
	f, err := os.Open(s.dir)
	if err != nil {
		return nil, fmt.Errorf("open template store: %w", err)
	}
	if err := filelock.Lock(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock template store: %w", err)
	}
	return func() { _ = filelock.Unlock(f); _ = f.Close() }, nil
}

func (s *Store) directory(name string) (string, error) {
	if err := validateName(name); err != nil {
		return "", err
	}
	dir := filepath.Join(s.dir, name)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("template %q is not a regular directory", name)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect template %q: %w", name, err)
	}
	return dir, nil
}

// versionNumbers includes quarantined version slots when reserving the next
// number: discovering corruption must never allow reuse of an old revision.
func versionNumbers(dir string, includeCorrupt bool) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []int{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list template versions: %w", err)
	}
	numbers := []int{}
	for _, entry := range entries {
		m := versionRE.FindStringSubmatch(entry.Name())
		if m == nil || (!includeCorrupt && m[2] != "") {
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, fmt.Errorf("parse template version %q: %w", entry.Name(), err)
		}
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	return numbers, nil
}

// Save preserves exact TOML bytes. Stage and fsync before exclusive hard-link
// publication: a crash cannot expose half a roster, and concurrent saves cannot
// overwrite a version. Ordinary overwrite-by-rename is unsuitable here.
func (s *Store) Save(name string, data []byte) (Version, error) {
	dir, err := s.directory(name)
	if err != nil {
		return Version{}, err
	}
	t, err := Parse(data)
	if err != nil {
		return Version{}, err
	}
	if t.Name != name {
		return Version{}, fmt.Errorf("template name %q does not match save name %q", t.Name, name)
	}
	if err := support.GuardTestWrite(dir); err != nil {
		return Version{}, err
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return Version{}, fmt.Errorf("create template store: %w", err)
	}
	unlock, err := s.lock()
	if err != nil {
		return Version{}, err
	}
	defer unlock()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Version{}, fmt.Errorf("create template directory: %w", err)
	}
	numbers, err := versionNumbers(dir, true)
	if err != nil {
		return Version{}, err
	}
	n := 1
	if len(numbers) > 0 {
		n = numbers[len(numbers)-1] + 1
	}
	f, err := os.CreateTemp(dir, ".template-*.tmp")
	if err != nil {
		return Version{}, fmt.Errorf("stage template version: %w", err)
	}
	temp := f.Name()
	defer os.Remove(temp)
	_, writeErr := f.Write(data)
	if writeErr == nil {
		writeErr = f.Sync()
	}
	info, statErr := f.Stat()
	closeErr := f.Close()
	if err := errors.Join(writeErr, statErr, closeErr); err != nil {
		return Version{}, fmt.Errorf("write staged template: %w", err)
	}
	for attempts := 0; attempts < 1024; attempts++ {
		if n <= 0 {
			return Version{}, fmt.Errorf("template version number exhausted")
		}
		path := filepath.Join(dir, fmt.Sprintf("v%d.toml", n))
		err := os.Link(temp, path)
		if errors.Is(err, os.ErrExist) {
			n++
			continue
		}
		if err != nil {
			return Version{}, fmt.Errorf("publish template version: %w", err)
		}
		if err := os.Remove(temp); err != nil {
			return Version{}, fmt.Errorf("remove staged template: %w", err)
		}
		// Persist both publication and a newly created template directory.
		for _, directory := range []string{dir, s.dir} {
			d, err := os.Open(directory)
			if err != nil {
				return Version{}, fmt.Errorf("open template directory for sync: %w", err)
			}
			syncErr := d.Sync()
			closeErr := d.Close()
			if err := errors.Join(syncErr, closeErr); err != nil {
				return Version{}, fmt.Errorf("sync template directory: %w", err)
			}
		}
		return versionOf(name, n, data, info.ModTime()), nil
	}
	return Version{}, fmt.Errorf("template save exceeded concurrent version reservation attempts")
}

func versionOf(name string, n int, data []byte, at time.Time) Version {
	return Version{Name: name, Version: n, Revision: fmt.Sprintf("%x", sha256.Sum256(data)), SavedAt: at.UTC()}
}

// Load returns exact stored bytes and pins their revision on the parsed
// template. Version zero means latest; an absent store is never created.
func (s *Store) Load(name string, version int) (*Template, Version, []byte, error) {
	return s.load(name, version, true)
}

// LoadReadOnly loads a pinned template without quarantining invalid versions.
func (s *Store) LoadReadOnly(name string, version int) (*Template, Version, []byte, error) {
	return s.load(name, version, false)
}

func (s *Store) load(name string, version int, quarantine bool) (*Template, Version, []byte, error) {
	dir, err := s.directory(name)
	if err != nil {
		return nil, Version{}, nil, err
	}
	if version < 0 {
		return nil, Version{}, nil, fmt.Errorf("template version must be non-negative")
	}
	unlock, err := s.lock()
	if err != nil {
		return nil, Version{}, nil, err
	}
	defer unlock()
	if version == 0 {
		nums, err := versionNumbers(dir, false)
		if err != nil {
			return nil, Version{}, nil, err
		}
		if len(nums) == 0 {
			return nil, Version{}, nil, fmt.Errorf("template %q: %w", name, os.ErrNotExist)
		}
		version = nums[len(nums)-1]
	}
	path := filepath.Join(dir, fmt.Sprintf("v%d.toml", version))
	info, err := os.Lstat(path)
	if err != nil {
		return nil, Version{}, nil, fmt.Errorf("inspect template version: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, Version{}, nil, fmt.Errorf("template version must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, Version{}, nil, fmt.Errorf("open template version: %w", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	closeErr := f.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, Version{}, nil, fmt.Errorf("read template version: %w", err)
	}
	t, err := Parse(data)
	if err == nil && t.Name != name {
		err = fmt.Errorf("stored template name %q does not match %q", t.Name, name)
	}
	if err != nil {
		// Invalid TOML and missing identity are corruption (including an empty
		// interrupted legacy write). Preserve named future templates verbatim.
		var generic map[string]any
		if _, syntaxErr := toml.Decode(string(data), &generic); syntaxErr == nil && generic["name"] != nil && generic["name"] != "" {
			return nil, Version{}, nil, fmt.Errorf("template %q version %d is not supported by this binary: %w", name, version, err)
		}
		if quarantine {
			if guardErr := support.GuardTestWrite(path); guardErr != nil {
				return nil, Version{}, nil, guardErr
			}
			// Do not replace an existing quarantine, which may be the only recoverable
			// copy of a previously damaged version.
			if _, statErr := os.Lstat(path + ".corrupt"); errors.Is(statErr, os.ErrNotExist) {
				if _, qerr := store.QuarantineCorrupt(path); qerr != nil {
					return nil, Version{}, nil, fmt.Errorf("invalid template (%v); quarantine: %w", err, qerr)
				}
			}
		}
		return nil, Version{}, nil, fmt.Errorf("invalid template version %d: %w", version, err)
	}
	v := versionOf(name, version, data, info.ModTime())
	t.source = &v
	return t, v, data, nil
}

// History is ordered oldest first. Unreadable versions are reported separately
// so one future or damaged version cannot hide usable history.
func (s *Store) History(name string) ([]Version, []VersionProblem, error) {
	return s.history(name, true)
}

// HistoryReadOnly reports versions without quarantining invalid versions.
func (s *Store) HistoryReadOnly(name string) ([]Version, []VersionProblem, error) {
	return s.history(name, false)
}

func (s *Store) history(name string, quarantine bool) ([]Version, []VersionProblem, error) {
	dir, err := s.directory(name)
	if err != nil {
		return nil, nil, err
	}
	nums, err := versionNumbers(dir, true)
	if err != nil {
		return nil, nil, err
	}
	result := make([]Version, 0, len(nums))
	problems := []VersionProblem{}
	previous := 0
	for _, n := range nums {
		if n == previous {
			continue
		}
		previous = n
		_, v, _, err := s.load(name, n, quarantine)
		if err != nil {
			problems = append(problems, VersionProblem{Name: name, Version: n, Error: err.Error()})
			continue
		}
		result = append(result, v)
	}
	return result, problems, nil
}

// List returns each template's latest usable version, sorted by name.
// Problems disclose newer unusable versions; Latest is zero when none load.
func (s *Store) List() ([]Summary, error) {
	return s.list(true)
}

// ListReadOnly reports usable summaries without quarantining invalid versions.
// A summary's Latest is not execution admission; load version zero explicitly.
func (s *Store) ListReadOnly() ([]Summary, error) {
	return s.list(false)
}

func (s *Store) list(quarantine bool) ([]Summary, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Summary{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	result := []Summary{}
	for _, entry := range entries {
		if !entry.IsDir() || !nameRE.MatchString(entry.Name()) {
			continue
		}
		name := entry.Name()
		history, problems, err := s.history(name, quarantine)
		if err != nil {
			result = append(result, Summary{Name: name, Problems: []VersionProblem{{Name: name, Error: err.Error()}}})
			continue
		}
		if len(history) == 0 && len(problems) == 0 {
			continue
		}
		summary := Summary{Name: name, Problems: problems}
		if len(history) > 0 {
			t, v, _, err := s.load(name, history[len(history)-1].Version, quarantine)
			if err != nil {
				summary.Problems = append(summary.Problems, VersionProblem{Name: name, Version: history[len(history)-1].Version, Error: err.Error()})
			} else {
				summary.Description, summary.Latest = t.Description, v
			}
		}
		result = append(result, summary)
	}
	return result, nil
}

func (s *Store) Remove(name string) error {
	dir, err := s.directory(name)
	if err != nil {
		return err
	}
	if err := support.GuardTestWrite(dir); err != nil {
		return err
	}
	unlock, err := s.lock()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove template %q: %w", name, err)
	}
	return nil
}
