// Package agentprofile keeps the owner-facing identity of an agent: a display
// name, a picture spec and when the profile was first seen. The stable agent id
// (a lane or workbench id such as claude-4, a squadron member name) stays
// underneath for the CLI and logs; the profile is only what people see.
//
// State is one file under the support directory, additive and atomic. A
// corrupt file is quarantined to <name>.corrupt and read as empty; a file
// stamped with a newer schema is read but never rewritten.
package agentprofile

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// SchemaVersion is the profiles file schema this build writes.
const SchemaVersion = 1

// ErrNewerSchema is returned by writers when the file was written by a newer
// Commandem. Readers still see the profiles.
var ErrNewerSchema = errors.New("agent profiles file is from a newer commandem; update before changing profiles")

// ErrNotFound is returned when a profile id has not been seen.
var ErrNotFound = errors.New("no such agent profile")

// MaxNameLen bounds a display name, in characters.
const MaxNameLen = 40

// Picture kinds. A robot is composed in the app from mascot parts and seeded by
// Seed (the agent id when empty); an image is a file the owner picked.
const (
	PictureRobot = "robot"
	PictureImage = "image"
)

// Picture is the picture spec. Pixels are never stored here.
type Picture struct {
	Kind string `json:"kind"`
	Seed string `json:"seed,omitempty"`
	Path string `json:"path,omitempty"`
}

// Profile is one agent's identity.
type Profile struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Picture   Picture   `json:"picture"`
	CreatedAt time.Time `json:"created_at"`
}

type fileDoc struct {
	SchemaVersion int                `json:"schema_version"`
	Profiles      map[string]Profile `json:"profiles"`
}

// Store reads and writes the profiles file and the editable name list.
type Store struct{ dir string }

// Open returns the store under the support directory.
func Open() *Store { return &Store{dir: support.Path()} }

// OpenAt returns a store rooted at dir (tests).
func OpenAt(dir string) *Store { return &Store{dir: dir} }

// ProfilesPath is the profiles file.
func (s *Store) ProfilesPath() string { return filepath.Join(s.dir, "agent_profiles.json") }

// NamesPath is the editable name list, one name per line, # for comments.
func (s *Store) NamesPath() string { return filepath.Join(s.dir, "agent_names.txt") }

// IsAgentID reports whether id is usable as a profile key.
func IsAgentID(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, r := range id {
		if !(r == '-' || r == '_' || r == '.' || r == ':' || r == '/' || r == '@' ||
			unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return false
		}
	}
	return true
}

// load reads the file. newer is true when it carries a newer schema. A corrupt
// file is quarantined and read as empty.
func (s *Store) load() (doc fileDoc, newer bool, err error) {
	doc = fileDoc{SchemaVersion: SchemaVersion, Profiles: map[string]Profile{}}
	b, rerr := os.ReadFile(s.ProfilesPath())
	if errors.Is(rerr, os.ErrNotExist) {
		return doc, false, nil
	}
	if rerr != nil {
		return doc, false, fmt.Errorf("agentprofile: read: %w", rerr)
	}
	var in fileDoc
	if jerr := json.Unmarshal(b, &in); jerr != nil || in.SchemaVersion < 1 {
		if _, qerr := store.QuarantineCorrupt(s.ProfilesPath()); qerr != nil {
			return doc, false, qerr
		}
		return doc, false, nil
	}
	if in.Profiles == nil {
		in.Profiles = map[string]Profile{}
	}
	return in, in.SchemaVersion > SchemaVersion, nil
}

func (s *Store) save(doc fileDoc) error {
	doc.SchemaVersion = SchemaVersion
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	return store.WriteAtomic(s.ProfilesPath(), append(b, '\n'), 0o600)
}

// Names returns the active name list: the owner's file when it has at least one
// usable line, else the built-in default.
func (s *Store) Names() (names []string, custom bool) {
	if b, err := os.ReadFile(s.NamesPath()); err == nil {
		if got := ParseNames(string(b)); len(got) > 0 {
			return got, true
		}
	}
	return append([]string(nil), DefaultNames...), false
}

// ParseNames reads a name list: one per line, blank lines and # comments
// skipped, invalid or duplicate (case-insensitive) names dropped.
func ParseNames(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if ValidName(line) != nil || seen[strings.ToLower(line)] {
			continue
		}
		seen[strings.ToLower(line)] = true
		out = append(out, line)
	}
	return out
}

// SetNames replaces the name list from text (a file's contents). It refuses a
// list with no usable name.
func (s *Store) SetNames(text string) (int, error) {
	got := ParseNames(text)
	if len(got) == 0 {
		return 0, errors.New("the name list has no usable names (one per line, up to 40 characters)")
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return 0, err
	}
	err := store.WriteAtomic(s.NamesPath(), []byte(strings.Join(got, "\n")+"\n"), 0o600)
	return len(got), err
}

// ResetNames removes the owner's list so the default applies again.
func (s *Store) ResetNames() error {
	err := os.Remove(s.NamesPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ValidName checks a display name.
func ValidName(name string) error {
	if strings.TrimSpace(name) != name || name == "" {
		return errors.New("a name cannot be empty or start or end with a space")
	}
	if utf8.RuneCountInString(name) > MaxNameLen {
		return fmt.Errorf("a name is at most %d characters", MaxNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("a name cannot contain control characters")
		}
	}
	return nil
}

// pickName chooses the first unused name starting at an offset derived from the
// id, so the same id on a fresh machine tends to land on the same name. When the
// list is exhausted it appends a number.
func pickName(id string, list []string, used map[string]bool) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	start := int(h.Sum32() % uint32(len(list)))
	for i := range list {
		n := list[(start+i)%len(list)]
		if !used[strings.ToLower(n)] {
			return n
		}
	}
	for k := 2; ; k++ {
		n := fmt.Sprintf("%s %d", list[start], k)
		if !used[strings.ToLower(n)] {
			return n
		}
	}
}

func usedNames(doc fileDoc) map[string]bool {
	used := map[string]bool{}
	for _, p := range doc.Profiles {
		used[strings.ToLower(p.Name)] = true
	}
	return used
}

// Ensure returns a profile for every id, creating the missing ones with an
// auto name and a robot picture seeded by the id. Names are written once and
// never change on their own. When the file carries a newer schema nothing is
// written: unseen ids get a transient profile named by their id and err is
// ErrNewerSchema alongside the usable result.
func (s *Store) Ensure(ids ...string) (map[string]Profile, error) {
	var out map[string]Profile
	var newerErr error
	run := func() error {
		doc, newer, err := s.load()
		if err != nil {
			return err
		}
		list, _ := s.Names()
		used := usedNames(doc)
		changed := false
		now := time.Now().UTC().Truncate(time.Second)
		sorted := append([]string(nil), ids...)
		sort.Strings(sorted)
		for _, id := range sorted {
			if !IsAgentID(id) {
				continue
			}
			if _, ok := doc.Profiles[id]; ok {
				continue
			}
			if newer {
				doc.Profiles[id] = Profile{ID: id, Name: id, Picture: Picture{Kind: PictureRobot}, CreatedAt: now}
				continue
			}
			name := pickName(id, list, used)
			used[strings.ToLower(name)] = true
			doc.Profiles[id] = Profile{ID: id, Name: name, Picture: Picture{Kind: PictureRobot}, CreatedAt: now}
			changed = true
		}
		out = doc.Profiles
		if newer {
			newerErr = ErrNewerSchema
			return nil
		}
		if changed {
			return s.save(doc)
		}
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, err
	}
	if err := store.WithLock(s.ProfilesPath(), run); err != nil {
		return nil, err
	}
	return out, newerErr
}

// Get returns one profile, creating it when unseen.
func (s *Store) Get(id string) (Profile, error) {
	m, err := s.Ensure(id)
	if p, ok := m[id]; ok {
		return p, err
	}
	if err == nil {
		err = fmt.Errorf("%w: %q is not a valid agent id", ErrNotFound, id)
	}
	return Profile{}, err
}

// modify runs fn on the profile under the lock; it never creates one.
func (s *Store) modify(id string, fn func(doc *fileDoc, p Profile) (Profile, error)) (Profile, error) {
	var got Profile
	err := store.WithLock(s.ProfilesPath(), func() error {
		doc, newer, err := s.load()
		if err != nil {
			return err
		}
		if newer {
			return ErrNewerSchema
		}
		p, ok := doc.Profiles[id]
		if !ok {
			return fmt.Errorf("%w: %q", ErrNotFound, id)
		}
		np, err := fn(&doc, p)
		if err != nil {
			return err
		}
		doc.Profiles[id] = np
		got = np
		return s.save(doc)
	})
	return got, err
}

// Rename sets a display name. Another agent's name is refused so a name never
// points at two agents.
func (s *Store) Rename(id, name string) (Profile, error) {
	name = strings.TrimSpace(name)
	if err := ValidName(name); err != nil {
		return Profile{}, err
	}
	if _, err := s.Ensure(id); err != nil && !errors.Is(err, ErrNewerSchema) {
		return Profile{}, err
	}
	return s.modify(id, func(doc *fileDoc, p Profile) (Profile, error) {
		for other, q := range doc.Profiles {
			if other != id && strings.EqualFold(q.Name, name) {
				return p, fmt.Errorf("the name %q is already used by %s", name, other)
			}
		}
		p.Name = name
		return p, nil
	})
}

// ParsePicture reads a picture spec: "robot", "robot:<seed>" or an absolute
// image path ("image:<path>" or a bare absolute path).
func ParsePicture(spec string) (Picture, error) {
	spec = strings.TrimSpace(spec)
	switch {
	case spec == "" || spec == PictureRobot:
		return Picture{Kind: PictureRobot}, nil
	case strings.HasPrefix(spec, "robot:"):
		seed := strings.TrimSpace(strings.TrimPrefix(spec, "robot:"))
		if seed == "" || len(seed) > 80 {
			return Picture{}, errors.New("robot:<seed> needs a seed of 1 to 80 characters")
		}
		return Picture{Kind: PictureRobot, Seed: seed}, nil
	}
	path := strings.TrimPrefix(spec, "image:")
	if !filepath.IsAbs(path) {
		return Picture{}, errors.New("a picture is robot, robot:<seed> or an absolute image path")
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return Picture{}, fmt.Errorf("image %s is not a readable file", path)
	}
	if st.Size() > 8<<20 {
		return Picture{}, errors.New("an image is at most 8 MB")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".heic", ".gif":
	default:
		return Picture{}, errors.New("an image is a png, jpg, heic or gif file")
	}
	return Picture{Kind: PictureImage, Path: path}, nil
}

// SetPicture records a picture spec for the agent.
func (s *Store) SetPicture(id string, pic Picture) (Profile, error) {
	if _, err := s.Ensure(id); err != nil && !errors.Is(err, ErrNewerSchema) {
		return Profile{}, err
	}
	return s.modify(id, func(_ *fileDoc, p Profile) (Profile, error) {
		p.Picture = pic
		return p, nil
	})
}
