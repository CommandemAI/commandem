package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	NamedSchemaVersion    = 1
	MaxNames              = 128
	MaxPreferenceKeyBytes = 4096
	maxNamesBytes         = 1 << 20
)

var laneNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)

var errNamedLockBusy = errors.New("announce: named store is busy; no state was changed")

// NameBinding identifies a durable tab, never a process or provider session.
// Existing names cannot be silently moved to another tab by a later caller.
type NameBinding struct {
	Name          string    `json:"name"`
	Project       string    `json:"project"`
	PreferenceKey string    `json:"preference_key"`
	CreatedAt     time.Time `json:"created_at"`
}

type nameRegistry struct {
	SchemaVersion int           `json:"schema_version"`
	Bindings      []NameBinding `json:"bindings"`
}

func ValidName(name string) bool { return laneNamePattern.MatchString(name) }

func validPreferenceKey(project, key string) bool {
	if !validProject(project) || !utf8.ValidString(key) || len(key) > MaxPreferenceKeyBytes ||
		(key != project && !strings.HasPrefix(key, project+"\x01")) {
		return false
	}
	for _, r := range key {
		if (r < 0x20 && r != '\x01') || r == 0x7f {
			return false
		}
	}
	return true
}

func validBinding(b NameBinding) bool {
	return ValidName(b.Name) && validPreferenceKey(b.Project, b.PreferenceKey) && !b.CreatedAt.IsZero()
}

// SetName creates a name or returns its unchanged existing exact binding.
// A name is create-only; accidental reassignment after an app restart refuses.
func SetName(b NameBinding) (NameBinding, error) {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}
	if !validBinding(b) {
		return NameBinding{}, errors.New("announce: invalid lane name or tab binding")
	}
	path := support.Path("announce_names.json")
	if path == "" {
		return NameBinding{}, errors.New("announce: support directory unavailable")
	}
	release, err := namedLock(path + ".lck")
	if err != nil {
		return NameBinding{}, err
	}
	defer release()
	bindings, err := readNames(path)
	if err != nil {
		return NameBinding{}, err
	}
	for _, old := range bindings {
		if old.Name != b.Name {
			continue
		}
		if old.Project != b.Project || old.PreferenceKey != b.PreferenceKey {
			return NameBinding{}, errors.New("announce: lane name is already bound to a different tab")
		}
		return old, nil
	}
	if len(bindings) >= MaxNames {
		return NameBinding{}, errors.New("announce: lane name limit reached")
	}
	bindings = append(bindings, b)
	sort.Slice(bindings, func(i, j int) bool { return bindings[i].Name < bindings[j].Name })
	data, err := json.MarshalIndent(nameRegistry{NamedSchemaVersion, bindings}, "", "  ")
	if err != nil {
		return NameBinding{}, err
	}
	if len(data) > maxNamesBytes {
		return NameBinding{}, errors.New("announce: lane name registry exceeds size limit")
	}
	if err := namedWriteAtomic(path, data); err != nil {
		return NameBinding{}, err
	}
	return b, nil
}

// ListNames is a read-only bounded inspection; missing state is an empty list.
func ListNames() ([]NameBinding, error) {
	return readNames(support.InspectionPath("announce_names.json"))
}

func LookupName(name string) (NameBinding, error) {
	if !ValidName(name) {
		return NameBinding{}, errors.New("announce: invalid lane name")
	}
	bindings, err := ListNames()
	if err != nil {
		return NameBinding{}, err
	}
	for _, b := range bindings {
		if b.Name == name {
			return b, nil
		}
	}
	return NameBinding{}, errors.New("announce: unknown lane name")
}

func readNames(path string) ([]NameBinding, error) {
	data, err := namedReadBounded(path, maxNamesBytes)
	if errors.Is(err, os.ErrNotExist) {
		return []NameBinding{}, nil
	}
	if err != nil {
		return nil, err
	}
	var registry nameRegistry
	if json.Unmarshal(data, &registry) != nil || registry.SchemaVersion != NamedSchemaVersion || registry.Bindings == nil || len(registry.Bindings) > MaxNames {
		return nil, errors.New("announce: invalid lane name registry")
	}
	seen := make(map[string]bool)
	for _, b := range registry.Bindings {
		if !validBinding(b) || seen[b.Name] {
			return nil, errors.New("announce: invalid or duplicate lane name binding")
		}
		seen[b.Name] = true
	}
	sort.Slice(registry.Bindings, func(i, j int) bool { return registry.Bindings[i].Name < registry.Bindings[j].Name })
	return registry.Bindings, nil
}

// namedReadBounded refuses special files and leaf symlinks, checks the opened
// descriptor and its identity, and never quarantines or alters inspected bytes.
// Ancestor directory replacement by another local process is not prevented.
func namedReadBounded(path string, limit int64) ([]byte, error) {
	if path == "" {
		return nil, errors.New("announce: support path unavailable")
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !namedDataFileSafe(before) || before.Size() > limit {
		return nil, errors.New("announce: state is not a bounded regular file")
	}
	flags, supported := namedReadFlags()
	if !supported {
		return nil, errors.New("announce: nofollow state reads are unsupported on this platform")
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !namedDataFileSafe(opened) || !os.SameFile(before, opened) || opened.Size() > limit {
		return nil, errors.New("announce: state changed before inspection")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("announce: state exceeds size limit")
	}
	after, err := os.Lstat(path)
	if err != nil || !namedDataFileSafe(after) || !os.SameFile(opened, after) || opened.Size() != after.Size() || !opened.ModTime().Equal(after.ModTime()) {
		return nil, errors.New("announce: state changed during inspection")
	}
	return data, nil
}

// Unique temp files avoid the shared predictable .tmp writer of legacy stores.
// A rename replaces a directory entry rather than following a destination link.
func namedWriteAtomic(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil && !namedDataFileSafe(info) {
		return errors.New("announce: destination is not a private owned file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".announce-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("announce: atomic state replacement: %w", err)
	}
	flags, supported := namedReadFlags()
	if !supported {
		return errors.New("announce: nofollow directory sync is unsupported")
	}
	directory, err := os.OpenFile(filepath.Dir(path), flags, 0)
	if err != nil {
		return err
	}
	defer directory.Close()
	if info, err := directory.Stat(); err != nil || !info.IsDir() {
		return errors.New("announce: state parent is not a directory")
	}
	return directory.Sync()
}

// namedLock uses the existing flock implementation and exactly the same wire
// lock path as Swift, but never follows or chmods an existing path. This is
// intentionally local to named stores; legacy store.Lock stays unchanged.
func namedLock(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	before, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil && !namedLockFileSafe(before) {
		return nil, errors.New("announce: unsafe named lock file")
	}
	flags, supported := namedReadFlags()
	if !supported {
		return nil, errors.New("announce: nofollow named locks unsupported on this platform")
	}
	f, err := os.OpenFile(path, flags|os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !namedLockFileSafe(opened) || (before != nil && !os.SameFile(before, opened)) {
		f.Close()
		return nil, errors.New("announce: unsafe or changed named lock file")
	}
	locked, err := filelock.TryLock(f)
	if err != nil || !locked {
		f.Close()
		if err != nil {
			return nil, err
		}
		return nil, errNamedLockBusy
	}
	release := func() { _ = filelock.Unlock(f); _ = f.Close() }
	current, err := os.Lstat(path)
	if err != nil || !namedLockFileSafe(current) || !os.SameFile(opened, current) {
		release()
		return nil, errors.New("announce: named lock changed during acquisition")
	}
	return release, nil
}
