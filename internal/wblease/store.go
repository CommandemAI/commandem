package wblease

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Store holds one lease file for each base project slug and reusable slot.
type Store struct{ dir string }

// New uses the supplied absolute directory for the per-project lease files.
func New(dir string) Store { return Store{dir: dir} }

// Default uses the configured Commandem support directory.
func Default() Store { return New(support.Path("workbenches")) }

// Read loads one lease. Missing and successfully quarantined leases read empty.
func (s Store) Read(baseSlug, baseProject, slot string) (*Lease, error) {
	return s.access(baseSlug, baseProject, slot, nil, false, nil)
}

// Write replaces the holder's lease for a slot under the base project's
// existing workbench slug. It refuses a slug collision with another base.
func (s Store) Write(baseSlug string, lease Lease) error {
	if err := lease.Validate(); err != nil {
		return err
	}
	_, err := s.access(baseSlug, lease.BaseProject, lease.Slot, &lease, false, nil)
	return err
}

// Delete clears one lease under its file lock. A newer schema and a lease
// belonging to another base project are refused just as they are on Write.
func (s Store) Delete(baseSlug, baseProject, slot string) error {
	_, err := s.access(baseSlug, baseProject, slot, nil, true, nil)
	return err
}

// DeleteTake clears the exact acquisition observed before removal. A new
// owner who took the same slot in the meantime keeps their lease.
func (s Store) DeleteTake(baseSlug string, original Lease) error {
	_, err := s.access(baseSlug, original.BaseProject, original.Slot, nil, true, func(current *Lease) bool {
		return current.SameTake(original)
	})
	return err
}

func (s Store) access(baseSlug, baseProject, slot string, lease *Lease, remove bool, update func(*Lease) bool) (*Lease, error) {
	if !filepath.IsAbs(s.dir) {
		return nil, errors.New("workbench lease requires an absolute state directory")
	}
	if !validSlug(baseSlug) || !validSlug(slot) || !filepath.IsLocal(baseSlug) || !filepath.IsLocal(slot+".json") {
		return nil, errors.New("workbench lease requires a valid base slug and slot")
	}
	dir := filepath.Join(s.dir, baseSlug)
	path := filepath.Join(dir, slot+".json")
	if err := support.GuardTestWrite(path); err != nil {
		return nil, err
	}
	if lease != nil {
		if err := os.MkdirAll(s.dir, 0o700); err != nil {
			return nil, err
		}
	}
	for _, directory := range []string{s.dir, dir} {
		if lease != nil && directory == dir {
			if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, err
			}
		}
		info, err := os.Lstat(directory)
		if lease == nil && errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("workbench lease state path %s is not a directory", directory)
		}
	}
	if _, err := os.Lstat(path); lease == nil && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if info, err := os.Lstat(path + ".lck"); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("workbench lease lock is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	unlock, err := store.Lock(path)
	if err != nil {
		return nil, err
	}
	defer unlock()

	old, err := load(path, slot)
	if err != nil {
		return nil, err
	}
	if old != nil && old.BaseProject != baseProject {
		return nil, errors.New("workbench lease slug already belongs to another base project")
	}
	if remove && old != nil {
		if update != nil && !update(old) {
			return old, nil
		}
		return nil, os.Remove(path)
	}
	if update != nil && old != nil {
		next := *old
		if update(&next) {
			if err := next.Validate(); err != nil {
				return nil, err
			}
			lease = &next
		}
	}
	if lease == nil {
		return old, nil
	}
	data, err := json.MarshalIndent(lease, "", "  ")
	if err != nil {
		return nil, err
	}
	return lease, store.WriteAtomic(path, append(data, '\n'), 0o600)
}

func load(path, slot string) (*Lease, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("workbench lease is not a regular file")
	}
	if info.Size() > 64<<10 {
		return nil, errors.New("workbench lease exceeds 64 KiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var version struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &version); err != nil {
		return quarantine(path)
	}
	if version.SchemaVersion > SchemaVersion {
		return nil, fmt.Errorf("%w (schema_version %d)", ErrNewerSchema, version.SchemaVersion)
	}
	var lease Lease
	if err := json.Unmarshal(data, &lease); err != nil {
		return quarantine(path)
	}
	if err := lease.Validate(); err != nil || lease.Slot != slot {
		return quarantine(path)
	}
	return &lease, nil
}

func quarantine(path string) (*Lease, error) {
	saved, err := store.QuarantineCorrupt(path)
	if err != nil {
		return nil, err
	}
	log.Warnf("workbench lease: corrupt record saved to %s", saved)
	return nil, nil
}

// Peek reads one lease without locks, validation or quarantine, for hot
// read-only checks. Anything unreadable, invalid or from a newer schema reads
// as no lease.
func (s Store) Peek(baseSlug, slot string) *Lease {
	if !filepath.IsAbs(s.dir) || !validSlug(baseSlug) || !validSlug(slot) {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(s.dir, baseSlug, slot+".json"))
	if err != nil {
		return nil
	}
	var l Lease
	if json.Unmarshal(data, &l) != nil || l.SchemaVersion != SchemaVersion || l.Slot != slot {
		return nil
	}
	return &l
}
